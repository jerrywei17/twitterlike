-- +goose Up
-- #標籤（小寫、不重複），供搜尋；顯示用的位置在讀取時由 text 解析。
ALTER TABLE tweets ADD COLUMN hashtags TEXT[] NOT NULL DEFAULT '{}';
CREATE INDEX tweets_hashtags_idx ON tweets USING gin (hashtags) WHERE retweet_of_tweet_id = 0;

-- 既有貼文：以近似服務端規則的正規表示式回填（之後的新貼文由服務端解析）。
UPDATE tweets t SET hashtags = sub.tags
FROM (
    SELECT tweets.id, array_agg(DISTINCT lower(m[1])) AS tags
    FROM tweets, regexp_matches(tweets.text, '(?:^|[^[:alnum:]_&#＃])[#＃]([[:alnum:]_]+)', 'g') AS m
    WHERE tweets.text ~ '[#＃]' AND m[1] !~ '^[[:digit:]_]+$' AND char_length(m[1]) <= 100
    GROUP BY tweets.id
) sub
WHERE t.id = sub.id;

-- +goose Down
DROP INDEX tweets_hashtags_idx;
ALTER TABLE tweets DROP COLUMN hashtags;
