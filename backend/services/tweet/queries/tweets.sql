-- name: CreateTweet :exec
INSERT INTO tweets (id, author_id, text, created_at)
VALUES ($1, $2, $3, $4);

-- name: GetTweet :one
SELECT id, author_id, text, created_at
FROM tweets
WHERE id = $1;

-- name: GetTweetsByIDs :many
SELECT id, author_id, text, created_at
FROM tweets
WHERE id = ANY(@ids::BIGINT[]);

-- name: InsertOutbox :exec
INSERT INTO outbox (id, topic, key, payload)
VALUES ($1, $2, $3, $4);
