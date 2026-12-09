// Package policy 定義哪些 RPC 對外開放、需要什麼身分、套用哪種限流。
// 不在表上的 RPC 一律不對外（gateway 回 not_found），新增 RPC 時必須在這裡明確開放。
package policy

import (
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1/authv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1/dmv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1/listv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1/mediav1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/moderation/v1/moderationv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1/notificationv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1/timelinev1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
)

// Access 是 RPC 需要的身分。
type Access int

const (
	// Public：不需登入，也不轉發身分（例如登入、註冊）。
	Public Access = iota
	// Optional：可匿名；帶了 token 就必須有效，並轉發身分。
	Optional
	// Required：必須帶有效的 access token（email 未驗證也可，例如驗證 email 本身）。
	Required
	// Verified：必須登入且 email 已驗證。未驗證的帳號只能讀取，所有寫入操作都應使用此等級。
	Verified
	// Admin：必須是 email 已驗證的管理者（管理後台）。
	Admin
)

// RateClass 是限流類別，額度見 ratelimit 套件。
type RateClass string

const (
	RateAuth  RateClass = "auth"  // 登入、註冊等：一律以 IP 計，額度最嚴
	RateWrite RateClass = "write" // 寫入
	RateRead  RateClass = "read"  // 讀取
	// RateTyping：私訊「正在輸入」（持續輸入時每 4 秒一次），與一般寫入分開計，避免占用寫入額度。
	RateTyping RateClass = "typing"
)

// 上游服務名稱，對應 gateway 設定中的 URL。
const (
	UpstreamAuth         = "auth"
	UpstreamTweet        = "tweet"
	UpstreamUser         = "user"
	UpstreamGraph        = "graph"
	UpstreamTimeline     = "timeline"
	UpstreamNotification = "notification"
	UpstreamMedia        = "media"
	UpstreamDM           = "dm"
	UpstreamModeration   = "moderation"
)

type Route struct {
	Upstream string
	Access   Access
	Rate     RateClass
}

// Routes 回傳對外開放的 RPC（key 為 Connect procedure 路徑）。
func Routes() map[string]Route {
	return map[string]Route{
		// auth
		authv1connect.AuthServiceRegisterProcedure:         {UpstreamAuth, Public, RateAuth},
		authv1connect.AuthServiceLoginProcedure:            {UpstreamAuth, Public, RateAuth},
		authv1connect.AuthServiceRefreshTokenProcedure:     {UpstreamAuth, Public, RateAuth},
		authv1connect.AuthServiceLogoutProcedure:           {UpstreamAuth, Public, RateAuth},
		authv1connect.AuthServiceSignInWithGoogleProcedure: {UpstreamAuth, Public, RateAuth},
		authv1connect.AuthServiceLinkGoogleProcedure:       {UpstreamAuth, Required, RateAuth},
		// 未驗證 email 的帳號也能刪除自己；需再次輸入密碼，因此與登入同樣嚴格限流
		authv1connect.AuthServiceDeleteAccountProcedure:         {UpstreamAuth, Required, RateAuth},
		authv1connect.AuthServiceSendEmailVerificationProcedure: {UpstreamAuth, Required, RateAuth},
		authv1connect.AuthServiceVerifyEmailProcedure:           {UpstreamAuth, Required, RateAuth},
		authv1connect.AuthServiceGetAccountProcedure:            {UpstreamAuth, Required, RateRead},
		authv1connect.AuthServiceRequestPasswordResetProcedure:  {UpstreamAuth, Public, RateAuth},
		authv1connect.AuthServiceResetPasswordProcedure:         {UpstreamAuth, Public, RateAuth},

		// tweet（BatchGetTweets 只給內部服務，不開放）
		tweetv1connect.TweetServiceCreateTweetProcedure:          {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceGetTweetProcedure:             {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceDeleteTweetProcedure:          {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceEditTweetProcedure:            {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceVotePollProcedure:             {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceListTweetEditsProcedure:       {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceListUserTweetsProcedure:       {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceListRepliesProcedure:          {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceListQuoteTweetsProcedure:      {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceSearchTweetsProcedure:         {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceListTrendingHashtagsProcedure: {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceLikeTweetProcedure:            {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceUnlikeTweetProcedure:          {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceRetweetProcedure:              {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceUnretweetProcedure:            {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceListLikedTweetsProcedure:      {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceListLikingUsersProcedure:      {UpstreamTweet, Optional, RateRead},
		tweetv1connect.TweetServiceListRetweetingUsersProcedure:  {UpstreamTweet, Optional, RateRead},
		// 書籤只有本人看得到；加入／移除仍是寫入，需已驗證
		tweetv1connect.TweetServiceBookmarkTweetProcedure:        {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceUnbookmarkTweetProcedure:      {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceListBookmarkedTweetsProcedure: {UpstreamTweet, Required, RateRead},
		tweetv1connect.TweetServicePinTweetProcedure:             {UpstreamTweet, Verified, RateWrite},
		tweetv1connect.TweetServiceUnpinTweetProcedure:           {UpstreamTweet, Verified, RateWrite},

		// user
		userv1connect.UserServiceGetMeProcedure:                   {UpstreamUser, Required, RateRead},
		userv1connect.UserServiceUpdateProfileProcedure:           {UpstreamUser, Verified, RateWrite},
		userv1connect.UserServiceChangeHandleProcedure:            {UpstreamUser, Verified, RateWrite},
		userv1connect.UserServiceSetAvatarProcedure:               {UpstreamUser, Verified, RateWrite},
		userv1connect.UserServiceRemoveAvatarProcedure:            {UpstreamUser, Verified, RateWrite},
		userv1connect.UserServiceSetBannerProcedure:               {UpstreamUser, Verified, RateWrite},
		userv1connect.UserServiceRemoveBannerProcedure:            {UpstreamUser, Verified, RateWrite},
		userv1connect.UserServiceCheckHandleAvailabilityProcedure: {UpstreamUser, Optional, RateRead},
		userv1connect.UserServiceGetProfileProcedure:              {UpstreamUser, Optional, RateRead},
		userv1connect.UserServiceGetProfileByHandleProcedure:      {UpstreamUser, Optional, RateRead},
		// 公開資料；graph 清單只回傳 ID，客戶端以此取得個人檔案（之後可由 gateway 聚合取代）
		userv1connect.UserServiceBatchGetProfilesProcedure: {UpstreamUser, Optional, RateRead},
		userv1connect.UserServiceSearchUsersProcedure:      {UpstreamUser, Optional, RateRead},

		// graph
		graphv1connect.GraphServiceFollowProcedure:           {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceUnfollowProcedure:         {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceListFollowersProcedure:    {UpstreamGraph, Optional, RateRead},
		graphv1connect.GraphServiceListFollowingProcedure:    {UpstreamGraph, Optional, RateRead},
		graphv1connect.GraphServiceGetFollowCountsProcedure:  {UpstreamGraph, Optional, RateRead},
		graphv1connect.GraphServiceGetRelationshipsProcedure: {UpstreamGraph, Required, RateRead},
		// 封鎖／靜音也是寫入：依「未驗證帳號只能讀」的規則需要已驗證。
		graphv1connect.GraphServiceBlockProcedure:              {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceUnblockProcedure:            {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceMuteProcedure:               {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceUnmuteProcedure:             {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceListBlockedUsersProcedure:   {UpstreamGraph, Required, RateRead},
		graphv1connect.GraphServiceListMutedUsersProcedure:     {UpstreamGraph, Required, RateRead},
		graphv1connect.GraphServiceListSuggestedUsersProcedure: {UpstreamGraph, Required, RateRead},
		graphv1connect.GraphServiceDismissSuggestionProcedure:  {UpstreamGraph, Verified, RateWrite},
		// 隱私設定與追蹤請求（拒絕請求同標示已讀：只移除別人對自己的請求，未驗證帳號也可以）
		graphv1connect.GraphServiceGetPrivacySettingsProcedure:    {UpstreamGraph, Required, RateRead},
		graphv1connect.GraphServiceUpdatePrivacySettingsProcedure: {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceListFollowRequestsProcedure:    {UpstreamGraph, Required, RateRead},
		graphv1connect.GraphServiceAcceptFollowRequestProcedure:   {UpstreamGraph, Verified, RateWrite},
		graphv1connect.GraphServiceDeclineFollowRequestProcedure:  {UpstreamGraph, Required, RateRead},

		// timeline
		timelinev1connect.TimelineServiceGetHomeTimelineProcedure: {UpstreamTimeline, Required, RateRead},
		timelinev1connect.TimelineServiceGetListTimelineProcedure: {UpstreamTimeline, Optional, RateRead},

		listv1connect.ListServiceCreateListProcedure:                {UpstreamGraph, Verified, RateWrite},
		listv1connect.ListServiceUpdateListProcedure:                {UpstreamGraph, Verified, RateWrite},
		listv1connect.ListServiceDeleteListProcedure:                {UpstreamGraph, Verified, RateWrite},
		listv1connect.ListServiceGetListProcedure:                   {UpstreamGraph, Optional, RateRead},
		listv1connect.ListServiceListUserListsProcedure:             {UpstreamGraph, Optional, RateRead},
		listv1connect.ListServiceListOwnListsForUserProcedure:       {UpstreamGraph, Required, RateRead},
		listv1connect.ListServiceAddListMemberProcedure:             {UpstreamGraph, Verified, RateWrite},
		listv1connect.ListServiceRemoveListMemberProcedure:          {UpstreamGraph, Verified, RateWrite},
		listv1connect.ListServiceListListMembersProcedure:           {UpstreamGraph, Optional, RateRead},
		timelinev1connect.TimelineServiceWatchHomeTimelineProcedure: {UpstreamTimeline, Required, RateRead},
		timelinev1connect.TimelineServiceWatchListTimelineProcedure: {UpstreamTimeline, Required, RateRead},

		// media（檔案本身由客戶端直傳物件儲存，不經過 gateway；GetMedia、BatchGetMedia 只給內部服務）
		mediav1connect.MediaServiceCreateUploadProcedure:   {UpstreamMedia, Verified, RateWrite},
		mediav1connect.MediaServiceCompleteUploadProcedure: {UpstreamMedia, Verified, RateWrite},

		// notification（標示已讀只改自己的狀態，未驗證帳號也可以）
		notificationv1connect.NotificationServiceListNotificationsProcedure:            {UpstreamNotification, Required, RateRead},
		notificationv1connect.NotificationServiceGetUnreadNotificationCountProcedure:   {UpstreamNotification, Required, RateRead},
		notificationv1connect.NotificationServiceMarkNotificationsReadProcedure:        {UpstreamNotification, Required, RateRead},
		notificationv1connect.NotificationServiceWatchUnreadNotificationCountProcedure: {UpstreamNotification, Required, RateRead},

		// dm（傳送需要已驗證；標示已讀同通知，只改自己的狀態）
		dmv1connect.DirectMessageServiceSendDirectMessageProcedure:           {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceListConversationsProcedure:           {UpstreamDM, Required, RateRead},
		dmv1connect.DirectMessageServiceListDirectMessagesProcedure:          {UpstreamDM, Required, RateRead},
		dmv1connect.DirectMessageServiceMarkConversationReadProcedure:        {UpstreamDM, Required, RateRead},
		dmv1connect.DirectMessageServiceUnsendDirectMessageProcedure:         {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceDeleteDirectMessageProcedure:         {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceDeleteConversationProcedure:          {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceAcceptMessageRequestProcedure:        {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceCreateGroupProcedure:                 {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceGetGroupProcedure:                    {UpstreamDM, Required, RateRead},
		dmv1connect.DirectMessageServiceRenameGroupProcedure:                 {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceAddGroupMembersProcedure:             {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceRemoveGroupMemberProcedure:           {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceSetGroupAdminProcedure:               {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceLeaveGroupProcedure:                  {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceSetTypingProcedure:                   {UpstreamDM, Verified, RateTyping},
		dmv1connect.DirectMessageServiceGetDirectMessageSettingsProcedure:    {UpstreamDM, Required, RateRead},
		dmv1connect.DirectMessageServiceUpdateDirectMessageSettingsProcedure: {UpstreamDM, Verified, RateWrite},
		dmv1connect.DirectMessageServiceGetUnreadConversationCountProcedure:  {UpstreamDM, Required, RateRead},
		dmv1connect.DirectMessageServiceWatchInboxProcedure:                  {UpstreamDM, Required, RateRead},

		// moderation（檢舉需要已驗證；其餘限管理者）
		moderationv1connect.ModerationServiceReportTweetProcedure:           {UpstreamModeration, Verified, RateWrite},
		moderationv1connect.ModerationServiceReportUserProcedure:            {UpstreamModeration, Verified, RateWrite},
		moderationv1connect.ModerationServiceReportDirectMessageProcedure:   {UpstreamModeration, Verified, RateWrite},
		moderationv1connect.ModerationServiceListReportCasesProcedure:       {UpstreamModeration, Admin, RateRead},
		moderationv1connect.ModerationServiceResolveReportCaseProcedure:     {UpstreamModeration, Admin, RateWrite},
		moderationv1connect.ModerationServiceUnsuspendUserProcedure:         {UpstreamModeration, Admin, RateWrite},
		moderationv1connect.ModerationServiceListModerationActionsProcedure: {UpstreamModeration, Admin, RateRead},
	}
}

// Streams 回傳長時間的 server streaming RPC：不套用一般的請求逾時，改用較長的串流逾時
// （上游服務會在此之前正常結束串流，見各 Watch RPC 的說明）。
func Streams() map[string]bool {
	return map[string]bool{
		timelinev1connect.TimelineServiceWatchHomeTimelineProcedure:                    true,
		timelinev1connect.TimelineServiceWatchListTimelineProcedure:                    true,
		notificationv1connect.NotificationServiceWatchUnreadNotificationCountProcedure: true,
		dmv1connect.DirectMessageServiceWatchInboxProcedure:                            true,
	}
}
