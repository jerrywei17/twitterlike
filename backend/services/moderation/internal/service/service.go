// Package service 實作檢舉與管理動作。
package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1"
	dmv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1"
	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	modv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/authctx"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/pagetoken"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/internal/store"
)

const (
	MaxCommentLen      = 300
	DefaultPageSize    = 20
	MaxPageSize        = 50
	RecentReportsLimit = 5

	statusOpen     = int16(modv1.CaseStatus_CASE_STATUS_OPEN)
	statusResolved = int16(modv1.CaseStatus_CASE_STATUS_RESOLVED)
	// actionUnsuspend 只出現在 actions 紀錄中。
	actionUnsuspend = int16(modv1.ModerationAction_MODERATION_ACTION_UNSUSPEND_USER)

	// TopicModerationEvents 是以 outbox 發出的事件（ReportCaseResolved）。
	TopicModerationEvents = "moderation.events.v1"
	// MaxResolvedReporters 是一個 ReportCaseResolved 最多帶的檢舉者數。
	MaxResolvedReporters = 1000
)

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNotFound        = errors.New("not found")
	// ErrCaseResolved：案件已處理。
	ErrCaseResolved = errors.New("case already resolved")
	ErrUpstream     = errors.New("upstream unavailable")
)

// Tweets 是 tweet 服務中用到的部分（GetTweet 以檢舉者身分呼叫）。
type Tweets interface {
	GetTweet(context.Context, *tweetv1.GetTweetRequest) (*tweetv1.GetTweetResponse, error)
	RemoveTweet(context.Context, *tweetv1.RemoveTweetRequest) (*tweetv1.RemoveTweetResponse, error)
}

type Users interface {
	GetProfile(context.Context, *userv1.GetProfileRequest) (*userv1.GetProfileResponse, error)
}

type Accounts interface {
	SuspendAccount(context.Context, *authv1.SuspendAccountRequest) (*authv1.SuspendAccountResponse, error)
	UnsuspendAccount(context.Context, *authv1.UnsuspendAccountRequest) (*authv1.UnsuspendAccountResponse, error)
}

// DirectMessages 是 dm 服務中用到的部分（GetDirectMessage 以檢舉者身分呼叫）。
type DirectMessages interface {
	GetDirectMessage(context.Context, *dmv1.GetDirectMessageRequest) (*dmv1.GetDirectMessageResponse, error)
}

type IDGenerator interface{ Next() (int64, error) }

type Service struct {
	pool     *pgxpool.Pool
	ids      IDGenerator
	tweets   Tweets
	users    Users
	accounts Accounts
	dms      DirectMessages
	now      func() time.Time
}

func New(pool *pgxpool.Pool, ids IDGenerator, tweets Tweets, users Users, accounts Accounts, dms DirectMessages) *Service {
	return &Service{pool: pool, ids: ids, tweets: tweets, users: users, accounts: accounts, dms: dms, now: time.Now}
}

// Case 是案件與最近的檢舉。
type Case struct {
	store.Case
	Recent []store.Report
}

func validateReport(reason modv1.ReportReason, comment string) (string, error) {
	if _, ok := modv1.ReportReason_name[int32(reason)]; !ok || reason == modv1.ReportReason_REPORT_REASON_UNSPECIFIED {
		return "", fmt.Errorf("%w: reason is required", ErrInvalidArgument)
	}
	comment = strings.TrimSpace(comment)
	if utf8.RuneCountInString(comment) > MaxCommentLen {
		return "", fmt.Errorf("%w: comment must be at most %d characters", ErrInvalidArgument, MaxCommentLen)
	}
	return comment, nil
}

// ReportTweet：ctx 須帶檢舉者身分（以其身分取得貼文，看不到的貼文不能檢舉）。轉推檢舉的是原文。
func (s *Service) ReportTweet(ctx context.Context, reporter, tweetID int64, reason modv1.ReportReason, comment string) error {
	comment, err := validateReport(reason, comment)
	if err != nil {
		return err
	}
	resp, err := s.tweets.GetTweet(ctx, &tweetv1.GetTweetRequest{Id: tweetID})
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeNotFound, connect.CodePermissionDenied:
			return ErrNotFound
		}
		return fmt.Errorf("%w: tweet: %w", ErrUpstream, err)
	}
	t := resp.GetTweet()
	if t.GetRetweetedTweet() != nil {
		t = t.GetRetweetedTweet()
	}
	if t.GetAuthorId() == reporter {
		return fmt.Errorf("%w: cannot report your own tweet", ErrInvalidArgument)
	}
	return s.report(ctx, reporter, target{tweetID: t.GetId(), userID: t.GetAuthorId(), tweetText: t.GetText()}, reason, comment)
}

// ReportUser 檢舉帳號。
func (s *Service) ReportUser(ctx context.Context, reporter, userID int64, reason modv1.ReportReason, comment string) error {
	comment, err := validateReport(reason, comment)
	if err != nil {
		return err
	}
	if userID == reporter {
		return fmt.Errorf("%w: cannot report yourself", ErrInvalidArgument)
	}
	if _, err := s.users.GetProfile(ctx, &userv1.GetProfileRequest{UserId: userID}); err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return ErrNotFound
		}
		return fmt.Errorf("%w: user: %w", ErrUpstream, err)
	}
	return s.report(ctx, reporter, target{userID: userID}, reason, comment)
}

// ReportDirectMessage 檢舉 peer 傳給 reporter 的訊息 messageID：以檢舉者身分向 dm 取得訊息，只保存這一則的文字與圖片數。
func (s *Service) ReportDirectMessage(ctx context.Context, reporter, peer, messageID int64, reason modv1.ReportReason, comment string) error {
	if peer <= 0 || messageID <= 0 || peer == reporter {
		return fmt.Errorf("%w: invalid peer_user_id or message_id", ErrInvalidArgument)
	}
	return s.reportMessage(ctx, reporter, &dmv1.GetDirectMessageRequest{PeerUserId: peer, MessageId: messageID}, reason, comment)
}

// ReportGroupMessage 檢舉群組 groupID 中別人傳的訊息 messageID（reporter 必須看得到它）；其餘同 ReportDirectMessage。
func (s *Service) ReportGroupMessage(ctx context.Context, reporter, groupID, messageID int64, reason modv1.ReportReason, comment string) error {
	if groupID <= 0 || messageID <= 0 {
		return fmt.Errorf("%w: invalid group_id or message_id", ErrInvalidArgument)
	}
	return s.reportMessage(ctx, reporter, &dmv1.GetDirectMessageRequest{GroupId: groupID, MessageId: messageID}, reason, comment)
}

func (s *Service) reportMessage(ctx context.Context, reporter int64, get *dmv1.GetDirectMessageRequest, reason modv1.ReportReason, comment string) error {
	comment, err := validateReport(reason, comment)
	if err != nil {
		return err
	}
	resp, err := s.dms.GetDirectMessage(authctx.WithUserID(ctx, reporter), get)
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeNotFound, connect.CodeInvalidArgument:
			return ErrNotFound
		}
		return fmt.Errorf("%w: dm: %w", ErrUpstream, err)
	}
	m := resp.GetMessage()
	if m.GetGroupEvent() != nil {
		return ErrNotFound // 群組的系統訊息：沒有內容可以審查
	}
	if m.GetSenderId() == reporter {
		return fmt.Errorf("%w: cannot report your own message", ErrInvalidArgument)
	}
	if m.GetUnsendTime() != nil {
		return ErrNotFound // 已收回：沒有內容可以審查
	}
	return s.report(ctx, reporter, target{
		dmMessageID: m.GetId(), userID: m.GetSenderId(), messageText: m.GetText(), messageImages: int32(len(m.GetMedia())),
	}, reason, comment)
}

// target 是被檢舉的對象：貼文（tweetID）、私訊（dmMessageID）或帳號（兩者皆 0）。
type target struct {
	tweetID, dmMessageID, userID int64
	tweetText, messageText       string
	messageImages                int32
}

func (s *Service) report(ctx context.Context, reporter int64, t target, reason modv1.ReportReason, comment string) error {
	caseID, err := s.ids.Next()
	if err != nil {
		return err
	}
	reportID, err := s.ids.Next()
	if err != nil {
		return err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		id, err := q.UpsertOpenCase(ctx, store.UpsertOpenCaseParams{
			ID: caseID, TweetID: t.tweetID, DmMessageID: t.dmMessageID, UserID: t.userID,
			TweetText: t.tweetText, MessageText: t.messageText, MessageImageCount: t.messageImages, Now: now, SortKey: reportID,
		})
		if err != nil {
			return fmt.Errorf("upsert case: %w", err)
		}
		if err := q.UpsertReport(ctx, store.UpsertReportParams{
			ID: reportID, CaseID: id, ReporterID: reporter, Reason: int16(reason), Comment: comment, CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("upsert report: %w", err)
		}
		return q.RecountReports(ctx, id)
	})
}

// Page 是一頁案件。
type Page struct {
	Cases []Case
	Next  string
}

func pageTokenPrefix(status int16) string { return fmt.Sprintf("cases%d:", status) }

// ListCases 列出案件（管理者）。
func (s *Service) ListCases(ctx context.Context, status modv1.CaseStatus, pageSize int32, pageToken string) (Page, error) {
	st := int16(status)
	if status == modv1.CaseStatus_CASE_STATUS_UNSPECIFIED {
		st = statusOpen
	}
	if st != statusOpen && st != statusResolved {
		return Page{}, fmt.Errorf("%w: unknown status", ErrInvalidArgument)
	}
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	if pageSize < 1 || pageSize > MaxPageSize {
		return Page{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	before := int64(1<<63 - 1)
	if pageToken != "" {
		v, err := pagetoken.Decode(pageTokenPrefix(st), pageToken)
		if err != nil {
			return Page{}, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
		}
		before = v
	}
	q := store.New(s.pool)
	rows, err := q.ListCases(ctx, store.ListCasesParams{Status: st, BeforeKey: before, MaxRows: pageSize + 1})
	if err != nil {
		return Page{}, fmt.Errorf("list cases: %w", err)
	}
	var next string
	if len(rows) > int(pageSize) {
		rows = rows[:pageSize]
		next = pagetoken.Encode(pageTokenPrefix(st), rows[len(rows)-1].SortKey)
	}
	cases, err := withRecent(ctx, q, rows)
	return Page{Cases: cases, Next: next}, err
}

func withRecent(ctx context.Context, q *store.Queries, rows []store.Case) ([]Case, error) {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	reports, err := q.RecentReports(ctx, store.RecentReportsParams{CaseIds: ids, PerCase: RecentReportsLimit})
	if err != nil {
		return nil, fmt.Errorf("recent reports: %w", err)
	}
	by := map[int64][]store.Report{}
	for _, r := range reports {
		by[r.CaseID] = append(by[r.CaseID], r)
	}
	out := make([]Case, len(rows))
	for i, r := range rows {
		out[i] = Case{Case: r, Recent: by[r.ID]}
	}
	return out, nil
}

// Resolve 處理案件（管理者）。
func (s *Service) Resolve(ctx context.Context, admin, caseID int64, action modv1.ModerationAction) (Case, error) {
	valid := []modv1.ModerationAction{
		modv1.ModerationAction_MODERATION_ACTION_DISMISS,
		modv1.ModerationAction_MODERATION_ACTION_REMOVE_TWEET,
		modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER,
	}
	if !slices.Contains(valid, action) {
		return Case{}, fmt.Errorf("%w: unknown action", ErrInvalidArgument)
	}
	key, err := s.ids.Next()
	if err != nil {
		return Case{}, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		c, err := q.LockCase(ctx, caseID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock case: %w", err)
		}
		if c.Status != statusOpen {
			return ErrCaseResolved
		}
		// 外部動作是冪等的：交易失敗重試時再執行一次也沒問題。持有案件的鎖，同一案件不會同時被處理兩次。
		switch action {
		case modv1.ModerationAction_MODERATION_ACTION_REMOVE_TWEET:
			if c.TweetID == 0 {
				return fmt.Errorf("%w: not a tweet case", ErrInvalidArgument)
			}
			if _, err := s.tweets.RemoveTweet(ctx, &tweetv1.RemoveTweetRequest{Id: c.TweetID}); err != nil && connect.CodeOf(err) != connect.CodeNotFound {
				return fmt.Errorf("%w: remove tweet: %w", ErrUpstream, err)
			}
		case modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER:
			if _, err := s.accounts.SuspendAccount(ctx, &authv1.SuspendAccountRequest{UserId: c.UserID}); err != nil && connect.CodeOf(err) != connect.CodeNotFound {
				return fmt.Errorf("%w: suspend: %w", ErrUpstream, err)
			}
		}
		resolved := pgtype.Timestamptz{Time: now, Valid: true}
		if action == modv1.ModerationAction_MODERATION_ACTION_SUSPEND_USER {
			others, err := q.ResolveOpenCasesOfUser(ctx, store.ResolveOpenCasesOfUserParams{
				UserID: c.UserID, Action: int16(action), ResolvedBy: admin, ResolvedAt: resolved, SortKey: key,
			})
			if err != nil {
				return fmt.Errorf("resolve cases of user: %w", err)
			}
			// 一併結案的其他案件：只告知檢舉者
			for _, o := range others {
				if o.ID == caseID {
					continue
				}
				if err := s.emitResolved(ctx, tx, store.Case{ID: o.ID, TweetID: o.TweetID, DmMessageID: o.DmMessageID, UserID: o.UserID, TweetText: o.TweetText}, action, false, now); err != nil {
					return err
				}
			}
		}
		if err := q.ResolveCase(ctx, store.ResolveCaseParams{
			ID: caseID, Action: int16(action), ResolvedBy: admin, ResolvedAt: resolved, SortKey: key,
		}); err != nil {
			return fmt.Errorf("resolve case: %w", err)
		}
		notifySubject := action != modv1.ModerationAction_MODERATION_ACTION_DISMISS
		if err := s.emitResolved(ctx, tx, c, action, notifySubject, now); err != nil {
			return err
		}
		return q.InsertAction(ctx, store.InsertActionParams{
			ID: key, AdminID: admin, Action: int16(action), UserID: c.UserID, TweetID: c.TweetID, DmMessageID: c.DmMessageID, CaseID: caseID, CreatedAt: now,
		})
	})
	if err != nil {
		return Case{}, err
	}
	q := store.New(s.pool)
	c, err := q.GetCase(ctx, caseID)
	if err != nil {
		return Case{}, fmt.Errorf("get case: %w", err)
	}
	cs, err := withRecent(ctx, q, []store.Case{c})
	if err != nil {
		return Case{}, err
	}
	return cs[0], nil
}

// emitResolved 發出 ReportCaseResolved；檢舉者多時每 MaxResolvedReporters 位一個事件。
func (s *Service) emitResolved(ctx context.Context, tx pgx.Tx, c store.Case, action modv1.ModerationAction, notifySubject bool, now time.Time) error {
	reporters, err := store.New(tx).ReporterIDsOfCase(ctx, c.ID)
	if err != nil {
		return fmt.Errorf("reporters: %w", err)
	}
	for first := true; first || len(reporters) > 0; first = false {
		chunk := reporters[:min(len(reporters), MaxResolvedReporters)]
		reporters = reporters[len(chunk):]
		id, err := s.ids.Next()
		if err != nil {
			return err
		}
		if err := outbox.Enqueue(ctx, tx, outbox.Message{
			ID: id, Topic: TopicModerationEvents, Key: []byte(strconv.FormatInt(c.UserID, 10)),
			Event: &eventsv1.ReportCaseResolved{
				EventId: id, CaseId: c.ID, TweetId: c.TweetID, DirectMessageId: c.DmMessageID, UserId: c.UserID, TweetText: c.TweetText,
				Action: action, ReporterIds: chunk, NotifySubject: notifySubject, ResolveTime: timestamppb.New(now),
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

// ActionPage 是一頁稽核紀錄。
type ActionPage struct {
	Actions []store.ListActionsRow
	Next    string
}

const actionsPageTokenPrefix = "act1:"

// ListActions 列出管理動作，最新在前；userID 非 0 時只列出針對該帳號的（管理者）。
func (s *Service) ListActions(ctx context.Context, userID int64, pageSize int32, pageToken string) (ActionPage, error) {
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	if pageSize < 1 || pageSize > MaxPageSize {
		return ActionPage{}, fmt.Errorf("%w: page_size must be 1-%d", ErrInvalidArgument, MaxPageSize)
	}
	if userID < 0 {
		return ActionPage{}, fmt.Errorf("%w: user_id must be >= 0", ErrInvalidArgument)
	}
	before := int64(1<<63 - 1)
	if pageToken != "" {
		v, err := pagetoken.Decode(actionsPageTokenPrefix, pageToken)
		if err != nil {
			return ActionPage{}, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
		}
		before = v
	}
	rows, err := store.New(s.pool).ListActions(ctx, store.ListActionsParams{BeforeID: before, UserID: userID, MaxRows: pageSize + 1})
	if err != nil {
		return ActionPage{}, fmt.Errorf("list actions: %w", err)
	}
	var next string
	if len(rows) > int(pageSize) {
		rows = rows[:pageSize]
		next = pagetoken.Encode(actionsPageTokenPrefix, rows[len(rows)-1].ID)
	}
	return ActionPage{Actions: rows, Next: next}, nil
}

// Unsuspend 解除停權（管理者）。
func (s *Service) Unsuspend(ctx context.Context, admin, userID int64) error {
	if _, err := s.accounts.UnsuspendAccount(ctx, &authv1.UnsuspendAccountRequest{UserId: userID}); err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return ErrNotFound
		}
		return fmt.Errorf("%w: unsuspend: %w", ErrUpstream, err)
	}
	id, err := s.ids.Next()
	if err != nil {
		return err
	}
	return store.New(s.pool).InsertAction(ctx, store.InsertActionParams{
		ID: id, AdminID: admin, Action: actionUnsuspend, UserID: userID, CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	})
}

// DeleteUser 清除被刪除帳號的資料：針對他的案件，以及他送出的檢舉（冪等）。
func (s *Service) DeleteUser(ctx context.Context, userID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.DeleteCasesOfUser(ctx, userID); err != nil {
			return fmt.Errorf("delete cases: %w", err)
		}
		ids, err := q.DeleteReportsBy(ctx, userID)
		if err != nil {
			return fmt.Errorf("delete reports: %w", err)
		}
		if len(ids) == 0 {
			return nil
		}
		if err := q.RecountCases(ctx, ids); err != nil {
			return fmt.Errorf("recount: %w", err)
		}
		return q.DeleteEmptyOpenCases(ctx, ids)
	})
}
