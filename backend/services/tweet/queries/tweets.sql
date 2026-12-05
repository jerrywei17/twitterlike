-- name: CreateTweet :exec
INSERT INTO tweets (id, author_id, text, created_at, in_reply_to_tweet_id, in_reply_to_user_id, conversation_id,
                    mention_user_ids, mention_ranges, hashtags, quoted_tweet_id)
VALUES (@id, @author_id, @text, @created_at, @in_reply_to_tweet_id, @in_reply_to_user_id, @conversation_id,
        @mention_user_ids::BIGINT[], @mention_ranges::INT[], @hashtags::TEXT[], @quoted_tweet_id);

-- name: GetTweet :one
SELECT * FROM tweets WHERE id = $1;

-- name: GetTweetsByIDs :many
SELECT * FROM tweets WHERE id = ANY(@ids::BIGINT[]);

-- name: AddReplyCount :exec
UPDATE tweets SET reply_count = reply_count + @delta WHERE id = @id;

-- name: DeleteTweet :one
DELETE FROM tweets WHERE id = $1 RETURNING *;

-- name: ListUserPosts :many
SELECT * FROM tweets
WHERE author_id = @author_id AND in_reply_to_tweet_id = 0 AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: ListUserMediaTweets :many
-- 個人頁「媒體」分頁：自己目前附有媒體的貼文（含回覆；轉推沒有自己的 tweet_media，自然排除）。
SELECT t.* FROM tweets t
WHERE t.author_id = @author_id AND t.id < @before_id
  AND EXISTS (SELECT 1 FROM tweet_media m WHERE m.tweet_id = t.id AND m.removed_in IS NULL)
ORDER BY t.id DESC
LIMIT @max_rows;

-- name: ListUserTweets :many
SELECT * FROM tweets
WHERE author_id = @author_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: ListReplies :many
SELECT * FROM tweets
WHERE in_reply_to_tweet_id = @tweet_id AND id > @after_id
ORDER BY id
LIMIT @max_rows;

-- name: RecentPostIDsByAuthors :many
SELECT a.author_id::BIGINT AS author_id, t.id
FROM unnest(@author_ids::BIGINT[]) AS a(author_id)
CROSS JOIN LATERAL (
    SELECT tweets.id FROM tweets
    WHERE tweets.author_id = a.author_id AND tweets.in_reply_to_tweet_id = 0
    ORDER BY tweets.id DESC
    LIMIT @per_author::INT
) t
ORDER BY 1, 2 DESC;

-- 帳號刪除：分批刪除（每批一個交易），回傳被刪貼文所回覆／轉推的對象以修正計數。
-- name: DeleteTweetsOfAuthor :many
DELETE FROM tweets
WHERE id IN (SELECT tweets.id FROM tweets WHERE tweets.author_id = @author_id LIMIT @max_rows)
RETURNING in_reply_to_tweet_id, retweet_of_tweet_id, quoted_tweet_id;

-- 帳號刪除：別人對此使用者貼文的轉推（原文已刪除）。
-- name: DeleteRetweetsOfUser :execrows
DELETE FROM tweets
WHERE id IN (
    SELECT tweets.id FROM tweets
    WHERE tweets.retweet_of_user_id = @user_id AND tweets.retweet_of_tweet_id <> 0
    LIMIT @max_rows
);

-- 帳號刪除：此使用者的按讚，回傳被按讚的貼文以修正按讚數。
-- name: DeleteLikesOfUser :many
DELETE FROM likes
WHERE (tweet_id, user_id) IN (SELECT l.tweet_id, l.user_id FROM likes l WHERE l.user_id = @user_id LIMIT @max_rows)
RETURNING tweet_id;

-- name: SubtractRetweetCounts :exec
UPDATE tweets t SET retweet_count = t.retweet_count - d.n
FROM (SELECT unnest(@ids::BIGINT[]) AS id, unnest(@counts::BIGINT[]) AS n) d
WHERE t.id = d.id AND t.author_id <> @author_id;

-- 不需排除任何作者：按讚者自己的貼文若被刪除，其按讚已由 FK cascade 一併刪除。
-- name: SubtractLikeCounts :exec
UPDATE tweets t SET like_count = t.like_count - d.n
FROM (SELECT unnest(@ids::BIGINT[]) AS id, unnest(@counts::BIGINT[]) AS n) d
WHERE t.id = d.id;

-- 不更新同一作者的貼文（它們也會被刪除）。
-- name: SubtractReplyCounts :exec
UPDATE tweets t SET reply_count = t.reply_count - d.n
FROM (SELECT unnest(@ids::BIGINT[]) AS id, unnest(@counts::BIGINT[]) AS n) d
WHERE t.id = d.id AND t.author_id <> @author_id;

-- name: SubtractQuoteCounts :exec
UPDATE tweets t SET quote_count = t.quote_count - d.n
FROM (SELECT unnest(@ids::BIGINT[]) AS id, unnest(@counts::BIGINT[]) AS n) d
WHERE t.id = d.id AND t.author_id <> @author_id;

-- 原文在這之間被刪除時更新不到列。
-- name: AddQuoteCount :execrows
UPDATE tweets SET quote_count = quote_count + @delta WHERE id = @id;

-- name: ListQuotes :many
SELECT * FROM tweets
WHERE quoted_tweet_id = @tweet_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: AddLikeCount :execrows
UPDATE tweets SET like_count = like_count + @delta WHERE id = @id;

-- name: AddRetweetCount :execrows
UPDATE tweets SET retweet_count = retweet_count + @delta WHERE id = @id;

-- name: InsertLike :execrows
INSERT INTO likes (tweet_id, user_id, id, created_at)
VALUES (@tweet_id, @user_id, @id, @created_at)
ON CONFLICT DO NOTHING;

-- name: DeleteLike :execrows
DELETE FROM likes WHERE tweet_id = @tweet_id AND user_id = @user_id;

-- name: InsertRetweet :execrows
INSERT INTO tweets (id, author_id, text, created_at, conversation_id, retweet_of_tweet_id, retweet_of_user_id)
VALUES (@id, @author_id, '', @created_at, @id, @retweet_of_tweet_id, @retweet_of_user_id)
ON CONFLICT (author_id, retweet_of_tweet_id) WHERE retweet_of_tweet_id <> 0 DO NOTHING;

-- name: GetRetweet :one
SELECT * FROM tweets WHERE author_id = @author_id AND retweet_of_tweet_id = @tweet_id;

-- name: DeleteRetweet :one
DELETE FROM tweets WHERE author_id = @author_id AND retweet_of_tweet_id = @tweet_id RETURNING id;

-- 刪除原文時一併刪除其轉推。
-- name: DeleteRetweetsOf :execrows
DELETE FROM tweets WHERE retweet_of_tweet_id = @tweet_id AND retweet_of_tweet_id <> 0;

-- name: ListLikedTweets :many
SELECT sqlc.embed(t), l.id AS like_id
FROM likes l JOIN tweets t ON t.id = l.tweet_id
WHERE l.user_id = @user_id AND l.id < @before_id
ORDER BY l.id DESC
LIMIT @max_rows;

-- name: ListLikingUsers :many
SELECT user_id, id FROM likes
WHERE tweet_id = @tweet_id AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: ListRetweetingUsers :many
SELECT author_id AS user_id, id FROM tweets
WHERE retweet_of_tweet_id = @tweet_id AND retweet_of_tweet_id <> 0 AND id < @before_id
ORDER BY id DESC
LIMIT @max_rows;

-- name: LikedAmong :many
SELECT tweet_id FROM likes WHERE user_id = @user_id AND tweet_id = ANY(@tweet_ids::BIGINT[]);

-- name: RetweetedAmong :many
SELECT retweet_of_tweet_id FROM tweets
WHERE author_id = @user_id AND retweet_of_tweet_id = ANY(@tweet_ids::BIGINT[]) AND retweet_of_tweet_id <> 0;

-- name: InsertBlock :exec
INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: DeleteBlock :exec
DELETE FROM blocks WHERE blocker_id = $1 AND blocked_id = $2;

-- name: BlockedEitherWay :one
SELECT EXISTS (
    SELECT 1 FROM blocks
    WHERE (blocker_id = @a AND blocked_id = @b) OR (blocker_id = @b AND blocked_id = @a)
);

-- user_ids 中與 user_id 之間有封鎖關係（任一方向）的人。
-- name: BlockRelatedAmong :many
SELECT b.blocked_id AS user_id FROM blocks b WHERE b.blocker_id = @user_id AND b.blocked_id = ANY(@user_ids::BIGINT[])
UNION
SELECT b.blocker_id FROM blocks b WHERE b.blocked_id = @user_id AND b.blocker_id = ANY(@user_ids::BIGINT[]);

-- name: DeleteBlocksOfUser :exec
DELETE FROM blocks WHERE blocker_id = @user_id OR blocked_id = @user_id;

-- 同一張圖片已用在別的貼文時違反主鍵（23505）。
-- name: InsertTweetMedia :exec
INSERT INTO tweet_media (media_id, tweet_id, position, url, width, height, alt_text, kind, poster_url, duration_ms, added_in)
VALUES (@media_id, @tweet_id, @position, @url, @width, @height, @alt_text, @kind, @poster_url, @duration_ms, @added_in);

-- 目前的媒體（不含編輯時移除的）。
-- name: MediaOfTweets :many
SELECT * FROM tweet_media WHERE tweet_id = ANY(@tweet_ids::BIGINT[]) AND removed_in IS NULL ORDER BY tweet_id, position;

-- 所有版本的媒體（編輯紀錄）。
-- name: AllMediaOfTweet :many
SELECT * FROM tweet_media WHERE tweet_id = $1 ORDER BY position;

-- 搜尋：@first 與 @patterns 為已跳脫的 '%term%'；@first 單獨列出，讓 trigram 索引可用（索引不支援 LIKE ALL(array)）。
-- name: SearchTweets :many
SELECT * FROM tweets
WHERE retweet_of_tweet_id = 0 AND id < @before_id
  AND text ILIKE @first::TEXT AND text ILIKE ALL(@patterns::TEXT[])
ORDER BY id DESC
LIMIT @max_rows;

-- 有 #標籤的搜尋：以標籤索引為主，@patterns（可為空）再過濾 text。
-- name: SearchTweetsByHashtags :many
SELECT * FROM tweets
WHERE retweet_of_tweet_id = 0 AND id < @before_id
  AND hashtags @> @tags::TEXT[] AND text ILIKE ALL(@patterns::TEXT[])
ORDER BY id DESC
LIMIT @max_rows;

-- 熱門標籤：@min_id 之後（不含受保護帳號的貼文）（以 Snowflake ID 表示時間）的貼文，依使用人數、貼文數排序。latest_id 用來取標籤的顯示寫法。
-- name: TrendingHashtags :many
SELECT tag::TEXT AS tag,
       count(DISTINCT tweets.author_id)::BIGINT AS user_count,
       count(*)::BIGINT AS tweet_count,
       max(tweets.id)::BIGINT AS latest_id
FROM tweets, unnest(tweets.hashtags) AS tag
WHERE tweets.id >= @min_id AND tweets.retweet_of_tweet_id = 0 AND cardinality(tweets.hashtags) > 0
  AND NOT EXISTS (SELECT 1 FROM protected_users p WHERE p.user_id = tweets.author_id) -- 受保護的貼文不計入
GROUP BY tag
ORDER BY user_count DESC, tweet_count DESC, tag
LIMIT @max_rows;

-- name: InsertBookmark :execrows
INSERT INTO bookmarks (tweet_id, user_id, id, created_at)
VALUES (@tweet_id, @user_id, @id, @created_at)
ON CONFLICT DO NOTHING;

-- name: DeleteBookmark :exec
DELETE FROM bookmarks WHERE user_id = @user_id AND tweet_id = @tweet_id;

-- name: ListBookmarkedTweets :many
SELECT sqlc.embed(t), b.id AS bookmark_id
FROM bookmarks b JOIN tweets t ON t.id = b.tweet_id
WHERE b.user_id = @user_id AND b.id < @before_id
ORDER BY b.id DESC
LIMIT @max_rows;

-- name: BookmarkedAmong :many
SELECT tweet_id FROM bookmarks WHERE user_id = @user_id AND tweet_id = ANY(@tweet_ids::BIGINT[]);

-- name: DeleteBookmarksOfUser :execrows
DELETE FROM bookmarks
WHERE (user_id, tweet_id) IN (SELECT b.user_id, b.tweet_id FROM bookmarks b WHERE b.user_id = @user_id LIMIT @max_rows);

-- name: UpsertPinnedTweet :exec
INSERT INTO pinned_tweets (user_id, tweet_id) VALUES (@user_id, @tweet_id)
ON CONFLICT (user_id) DO UPDATE SET tweet_id = EXCLUDED.tweet_id;

-- name: DeletePinnedTweet :exec
DELETE FROM pinned_tweets WHERE user_id = @user_id AND tweet_id = @tweet_id;

-- name: GetPinnedTweet :one
SELECT t.* FROM pinned_tweets p JOIN tweets t ON t.id = p.tweet_id WHERE p.user_id = @user_id;

-- name: PinnedAmong :many
SELECT tweet_id FROM pinned_tweets WHERE tweet_id = ANY(@tweet_ids::BIGINT[]);

-- name: InsertProtected :exec
INSERT INTO protected_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: DeleteProtected :exec
DELETE FROM protected_users WHERE user_id = $1;

-- name: ProtectedAmong :many
SELECT user_id FROM protected_users WHERE user_id = ANY(@user_ids::BIGINT[]);

-- name: InsertSuspended :exec
INSERT INTO suspended_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: DeleteSuspended :exec
DELETE FROM suspended_users WHERE user_id = $1;

-- name: SuspendedAmong :many
SELECT user_id FROM suspended_users WHERE user_id = ANY(@user_ids::BIGINT[]);
