-- +goose Up
-- 搜尋使用者：handle 與顯示名稱的部分比對（ILIKE '%…%'）。pg_trgm 是 trusted extension，資料庫擁有者即可建立。
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX profiles_handle_trgm_idx ON profiles USING gin (lower(handle) gin_trgm_ops);
CREATE INDEX profiles_display_name_trgm_idx ON profiles USING gin (lower(display_name) gin_trgm_ops);

-- +goose Down
DROP INDEX profiles_display_name_trgm_idx;
DROP INDEX profiles_handle_trgm_idx;
