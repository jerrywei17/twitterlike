-- name: CreateTweet :exec
INSERT INTO tweets (id, author_id, text, created_at, in_reply_to_tweet_id, in_reply_to_user_id, conversation_id)
VALUES ($1, $2, $3, $4, $5, $6, $7);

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

-- 帳號刪除：分批刪除（每批一個交易），回傳被刪貼文所回覆的對象以修正回覆數。
-- name: DeleteTweetsOfAuthor :many
DELETE FROM tweets
WHERE id IN (SELECT tweets.id FROM tweets WHERE tweets.author_id = @author_id LIMIT @max_rows)
RETURNING in_reply_to_tweet_id;

-- 不更新同一作者的貼文（它們也會被刪除）。
-- name: SubtractReplyCounts :exec
UPDATE tweets t SET reply_count = t.reply_count - d.n
FROM (SELECT unnest(@ids::BIGINT[]) AS id, unnest(@counts::BIGINT[]) AS n) d
WHERE t.id = d.id AND t.author_id <> @author_id;
