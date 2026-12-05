-- name: LockTweetForEdit :one
SELECT * FROM tweets WHERE id = $1 FOR UPDATE;

-- name: TweetHasMedia :one
SELECT EXISTS (SELECT 1 FROM tweet_media WHERE tweet_id = $1 AND removed_in IS NULL);

-- name: UpdateTweetText :one
UPDATE tweets
SET text = @text, mention_user_ids = @mention_user_ids, mention_ranges = @mention_ranges, hashtags = @hashtags,
    edit_count = edit_count + 1, edited_at = @edited_at
WHERE id = @id
RETURNING *;

-- name: InsertTweetEdit :exec
INSERT INTO tweet_edits (tweet_id, seq, text, created_at) VALUES (@tweet_id, @seq, @text, @created_at);

-- name: ListTweetEdits :many
SELECT seq, text, created_at FROM tweet_edits WHERE tweet_id = $1 ORDER BY seq DESC;

-- name: MarkMediaRemoved :exec
UPDATE tweet_media SET removed_in = @version
WHERE tweet_id = @tweet_id AND media_id = ANY(@media_ids::BIGINT[]) AND removed_in IS NULL;

-- name: UpdateMediaAltText :exec
UPDATE tweet_media SET alt_text = @alt_text WHERE tweet_id = @tweet_id AND media_id = @media_id;

-- name: HasPoll :one
SELECT EXISTS (SELECT 1 FROM polls WHERE tweet_id = $1);
