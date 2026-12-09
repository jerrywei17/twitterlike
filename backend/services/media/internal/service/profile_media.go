package service

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"

	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/store"
)

// maxProfilesPerRequest 是 UserService.BatchGetProfiles 一次最多查詢的人數。
const maxProfilesPerRequest = 100

// ProfileClient 是 media 用到的 UserService 方法：確認頭像、封面是否仍在使用。
type ProfileClient interface {
	BatchGetProfiles(context.Context, *userv1.BatchGetProfilesRequest) (*userv1.BatchGetProfilesResponse, error)
}

// WithProfiles 設定 user 服務 client（未設定時不清除沒有使用的頭像與封面）。
func (s *Service) WithProfiles(p ProfileClient) *Service {
	s.profiles = p
	return s
}

// profileMediaURL 比對個人檔案網址中的媒體 ID（avatars/<id>.jpg、banners/<id>.jpg）。
// 只看路徑結尾，不比對網址前綴：公開網址的前綴（CDN）改過時，舊網址仍算在使用中。
var profileMediaURL = regexp.MustCompile(`/(?:avatars|banners)/([0-9]+)\.jpg$`)

func profileMediaID(url string) (int64, bool) {
	m := profileMediaURL.FindStringSubmatch(url)
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	return id, err == nil
}

// ProfileSweep 是 SweepUnusedProfileMedia 的結果。
type ProfileSweep struct {
	Confirmed int // 確認正在使用（之後不再檢查）
	Deleted   int // 沒有使用而刪除
	Skipped   int // 擁有者的個人檔案不存在（帳號刪除中或尚未建立），下次再檢查
}

// SweepUnusedProfileMedia 檢查上傳超過 maxAge、還沒確認正在使用的頭像與封面（一批）：
// 是擁有者目前頭像或封面的標記為使用中，其他的刪除（上傳後沒有設定、或 v0.22.0 之前就被換掉的）。
// user 服務只接受 6 小時內上傳的媒體（user 的 MaxMediaAge），maxAge 須大於它，刪除時才不會剛好被設定上去。
func (s *Service) SweepUnusedProfileMedia(ctx context.Context, maxAge time.Duration) (ProfileSweep, error) {
	var res ProfileSweep
	if s.profiles == nil {
		return res, nil
	}
	q := store.New(s.pool)
	rows, err := q.ListUnconfirmedProfileMedia(ctx, store.ListUnconfirmedProfileMediaParams{
		Before: s.now().Add(-maxAge), MaxRows: purgeBatchSize,
	})
	if err != nil || len(rows) == 0 {
		return res, err
	}

	var owners []int64
	seen := map[int64]bool{}
	for _, r := range rows {
		if !seen[r.OwnerID] {
			seen[r.OwnerID] = true
			owners = append(owners, r.OwnerID)
		}
	}
	found := map[int64]bool{}
	inUse := map[int64]bool{}
	for start := 0; start < len(owners); start += maxProfilesPerRequest {
		pr, err := s.profiles.BatchGetProfiles(ctx, &userv1.BatchGetProfilesRequest{
			UserIds: owners[start:min(start+maxProfilesPerRequest, len(owners))],
		})
		if err != nil {
			return res, fmt.Errorf("get profiles: %w", err)
		}
		for _, p := range pr.GetProfiles() {
			found[p.GetUserId()] = true
			for _, u := range []string{p.GetAvatarUrl(), p.GetBannerUrl()} {
				if id, ok := profileMediaID(u); ok {
					inUse[id] = true
				}
			}
		}
	}

	var confirm, unused []int64
	for _, r := range rows {
		switch {
		case !found[r.OwnerID]:
			res.Skipped++
		case inUse[r.ID]:
			confirm = append(confirm, r.ID)
		default:
			unused = append(unused, r.ID)
		}
	}
	if len(confirm) > 0 {
		if err := q.MarkInUse(ctx, confirm); err != nil {
			return res, fmt.Errorf("mark in use: %w", err)
		}
		res.Confirmed = len(confirm)
	}
	if len(unused) > 0 {
		deleted, err := q.DeleteUnusedProfileMedia(ctx, unused)
		if err != nil {
			return res, fmt.Errorf("delete media: %w", err)
		}
		keys := make([]string, 0, len(deleted))
		for _, d := range deleted {
			keys = append(keys, objectKeys(d.ID, d.Purpose)...)
		}
		// 資料列已刪除；檔案刪除失敗只會留下沒有被引用的檔案
		s.removeBestEffort(ctx, keys...)
		res.Deleted = len(deleted)
	}
	return res, nil
}
