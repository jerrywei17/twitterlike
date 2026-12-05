-- name: InsertPoll :exec
INSERT INTO polls (tweet_id, ends_at) VALUES (@tweet_id, @ends_at);

-- name: InsertPollOptions :exec
INSERT INTO poll_options (tweet_id, position, label)
SELECT @tweet_id::BIGINT, o.ord::SMALLINT, o.label
FROM unnest(@labels::TEXT[]) WITH ORDINALITY AS o(label, ord);

-- name: PollsAmong :many
SELECT * FROM polls WHERE tweet_id = ANY(@tweet_ids::BIGINT[]);

-- name: PollOptionsAmong :many
SELECT * FROM poll_options WHERE tweet_id = ANY(@tweet_ids::BIGINT[]) ORDER BY tweet_id, position;

-- name: PollVotesAmong :many
SELECT tweet_id, position FROM poll_votes WHERE user_id = @user_id AND tweet_id = ANY(@tweet_ids::BIGINT[]);

-- name: GetPollForVote :one
-- 鎖住投票列（FOR SHARE）：與貼文刪除互斥，投票期間不會被刪掉。
SELECT p.ends_at, t.author_id, (SELECT count(*) FROM poll_options o WHERE o.tweet_id = p.tweet_id)::INT AS option_count
FROM polls p JOIN tweets t ON t.id = p.tweet_id
WHERE p.tweet_id = $1
FOR SHARE OF p;

-- name: InsertPollVote :execrows
INSERT INTO poll_votes (tweet_id, user_id, position, created_at)
VALUES (@tweet_id, @user_id, @position, @created_at)
ON CONFLICT DO NOTHING;

-- name: AddPollVote :exec
UPDATE poll_options SET vote_count = vote_count + 1 WHERE tweet_id = @tweet_id AND position = @position;

-- name: DeletePollVotesOfUser :execrows
-- 帳號刪除：移除投票紀錄，票數保留（匿名）。
DELETE FROM poll_votes
WHERE (tweet_id, user_id) IN (SELECT v.tweet_id, v.user_id FROM poll_votes v WHERE v.user_id = @user_id LIMIT @max_rows);

-- 已結束、尚未發出 PollEnded 的投票（鎖住，多個執行個體不會重複處理）。
-- name: ClaimEndedPolls :many
SELECT p.tweet_id, p.ends_at, t.author_id
FROM polls p JOIN tweets t ON t.id = p.tweet_id
WHERE p.ended_event_at IS NULL AND p.ends_at <= @now
ORDER BY p.ends_at
LIMIT @max_rows
FOR UPDATE OF p SKIP LOCKED;

-- name: PollVoterIDsAfter :many
SELECT user_id FROM poll_votes WHERE tweet_id = @tweet_id AND user_id > @after_id ORDER BY user_id LIMIT @max_rows;

-- name: MarkPollEndedEvent :exec
UPDATE polls SET ended_event_at = @at WHERE tweet_id = @tweet_id;
