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
