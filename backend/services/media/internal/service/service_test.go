package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/s3test"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/storage"
	"github.com/jerrywei17/twitterlike/backend/services/media/internal/store"
	"github.com/jerrywei17/twitterlike/backend/services/media/migrations"
)

const maxUpload = 64 << 10

func setup(t *testing.T) (*Service, context.Context, string) {
	t.Helper()
	svc, ctx, endpoint, _ := setupWith(t, false)
	return svc, ctx, endpoint
}

// setupWith 在 split 為 true 時把公開物件放在另一個 bucket（同 GCS 的部署方式），回傳私人 bucket 名稱。
func setupWith(t *testing.T, split bool) (*Service, context.Context, string, string) {
	t.Helper()
	endpoint := s3test.New(t)
	bucket := s3test.Bucket(t)
	publicBucket := bucket
	if split {
		publicBucket = s3test.Bucket(t)
	}
	pool := pgtest.New(t, migrations.FS)
	ctx := context.Background()
	st, err := storage.New(storage.Config{
		Endpoint: endpoint, Region: "us-east-1", Bucket: bucket, PublicBucket: publicBucket,
		AccessKey: s3test.AccessKey, SecretKey: s3test.SecretKey,
	}, PublicPrefixes...)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureBucket(ctx, UploadPrefix); err != nil {
		t.Fatal(err)
	}
	ids, err := idgen.New(1)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(pool, ids, st, Config{
		PublicBaseURL: endpoint + "/" + publicBucket + "/", MaxUploadBytes: maxUpload, MaxVideoBytes: 4 << 20, MaxGIFBytes: 1 << 20, UploadTTL: time.Minute,
	})
	t.Cleanup(svc.Close)
	return svc, ctx, endpoint, bucket
}

// post 依 CreateUpload 的結果以 multipart POST 上傳檔案，回傳 HTTP 狀態碼。
// 連線錯誤時重試：整包測試平行跑時，到共用 MinIO 的連線偶爾會被 reset；同一張表單重新上傳只會覆寫同一個物件。
func post(t *testing.T, up Upload, data []byte) int {
	t.Helper()
	var err error
	for attempt := range 3 {
		var code int
		if code, err = postOnce(t, up, data); err == nil {
			return code
		}
		time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
	}
	t.Fatal(err)
	return 0
}

func postOnce(t *testing.T, up Upload, data []byte) (int, error) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	keys := make([]string, 0, len(up.Fields))
	for k := range up.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := w.WriteField(k, up.Fields[k]); err != nil {
			t.Fatal(err)
		}
	}
	fw, err := w.CreateFormFile("file", "photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = w.Close()
	res, err := http.Post(up.URL, w.FormDataContentType(), &body)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, nil
}

func photo(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAvatarUploadFlow(t *testing.T) {
	svc, ctx, _ := setup(t)

	up, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	if up.MaxBytes != maxUpload || up.Media.State != StatePending || svc.URL(up.Media) != "" {
		t.Fatalf("unexpected upload: %+v", up)
	}

	// 還沒上傳就 Complete
	if _, err := svc.CompleteUpload(ctx, 1, up.Media.ID); !errors.Is(err, ErrNotUploaded) {
		t.Fatalf("complete before upload: err = %v, want ErrNotUploaded", err)
	}

	if code := post(t, up, photo(t, 640, 480)); code != http.StatusNoContent {
		t.Fatalf("upload status = %d, want 204", code)
	}

	// 別人不能完成或使用
	if _, err := svc.CompleteUpload(ctx, 2, up.Media.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("complete by other user: err = %v, want ErrNotFound", err)
	}

	m, err := svc.CompleteUpload(ctx, 1, up.Media.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m.State != StateReady || m.Width != AvatarSize || m.Height != AvatarSize || !m.ReadyAt.Valid {
		t.Fatalf("media after complete = %+v", m)
	}

	// 公開網址可匿名讀取，且是 400×400 JPEG
	res, err := http.Get(svc.URL(m))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("GET %s = %d %s", svc.URL(m), res.StatusCode, res.Header.Get("Content-Type"))
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || format != "jpeg" || cfg.Width != AvatarSize || cfg.Height != AvatarSize {
		t.Fatalf("avatar = %s %dx%d (%v)", format, cfg.Width, cfg.Height, err)
	}

	// 原檔已刪除；再次 Complete 回傳同樣結果
	if _, err := svc.store.Get(ctx, uploadKey(m.ID), maxUpload); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("original upload still exists: %v", err)
	}
	again, err := svc.CompleteUpload(ctx, 1, up.Media.ID)
	if err != nil || again.ID != m.ID || again.State != StateReady {
		t.Fatalf("second complete = %+v, %v", again, err)
	}

	// 原檔（uploads/）不可公開讀取
	up2, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	if code := post(t, up2, photo(t, 10, 10)); code != http.StatusNoContent {
		t.Fatalf("upload status = %d", code)
	}
	res, err = http.Get(svc.cfg.PublicBaseURL + "/" + uploadKey(up2.Media.ID))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("anonymous GET of original = %d, want 403", res.StatusCode)
	}
}

func TestUploadRejected(t *testing.T) {
	svc, ctx, _ := setup(t)

	if _, err := svc.CreateUpload(ctx, 1, 0); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("unspecified purpose: err = %v, want ErrInvalidArgument", err)
	}

	// 超過大小上限：物件儲存依簽章的 policy 拒絕
	up, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	if code := post(t, up, make([]byte, maxUpload+1)); code < 400 {
		t.Errorf("oversized upload status = %d, want 4xx", code)
	}
	// 表單只能寫到簽好的 key
	other := up
	other.Fields = map[string]string{}
	for k, v := range up.Fields {
		other.Fields[k] = v
	}
	other.Fields["key"] = AvatarPrefix + "evil.jpg"
	if code := post(t, other, photo(t, 10, 10)); code < 400 {
		t.Errorf("upload to another key status = %d, want 4xx", code)
	}

	// 不是圖片
	if code := post(t, up, []byte("definitely not an image")); code != http.StatusNoContent {
		t.Fatalf("upload status = %d", code)
	}
	if _, err := svc.CompleteUpload(ctx, 1, up.Media.ID); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("garbage: err = %v, want ErrInvalidArgument", err)
	}
	if _, err := svc.CompleteUpload(ctx, 1, 12345); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
}

func TestPurgeUser(t *testing.T) {
	svc, ctx, _ := setup(t)

	up, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	post(t, up, photo(t, 50, 50))
	ready, err := svc.CompleteUpload(ctx, 1, up.Media.ID)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	post(t, pending, photo(t, 50, 50))
	keep, err := svc.CreateUpload(ctx, 2, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}

	for range 2 { // 可重複執行
		n, err := svc.PurgeUser(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		_ = n
	}
	for _, id := range []int64{ready.ID, pending.Media.ID} {
		if _, err := svc.Get(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("media %d after purge: err = %v", id, err)
		}
	}
	if _, err := svc.store.Get(ctx, objectKey(ready.ID, ready.Purpose), maxUpload); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("avatar object after purge: %v", err)
	}
	if _, err := svc.store.Get(ctx, uploadKey(pending.Media.ID), maxUpload); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("upload object after purge: %v", err)
	}
	if _, err := svc.Get(ctx, keep.Media.ID); err != nil {
		t.Errorf("other user's media: %v", err)
	}
	// 刪除後（舊 token）不能再上傳
	if _, err := svc.CreateUpload(ctx, 1, PurposeAvatar); !errors.Is(err, ErrUserDeleted) {
		t.Errorf("create after purge: err = %v, want ErrUserDeleted", err)
	}
}

func TestSweepExpired(t *testing.T) {
	svc, ctx, _ := setup(t)

	old, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	post(t, old, photo(t, 20, 20))
	done, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	post(t, done, photo(t, 20, 20))
	if _, err := svc.CompleteUpload(ctx, 1, done.Media.ID); err != nil {
		t.Fatal(err)
	}

	svc.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	fresh, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}

	n, err := svc.SweepExpired(ctx, time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("SweepExpired = %d, %v; want 1", n, err)
	}
	if _, err := svc.Get(ctx, old.Media.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired pending media: err = %v", err)
	}
	if _, err := svc.store.Get(ctx, uploadKey(old.Media.ID), maxUpload); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("expired upload object: %v", err)
	}
	for _, id := range []int64{done.Media.ID, fresh.Media.ID} {
		if _, err := svc.Get(ctx, id); err != nil {
			t.Errorf("media %d should be kept: %v", id, err)
		}
	}
	// 被清掉的上傳不能再完成
	if _, err := svc.CompleteUpload(ctx, 1, old.Media.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("complete swept upload: err = %v, want ErrNotFound", err)
	}
}

// readyImage 建立、上傳並完成一張 w×h 的貼文圖片。
func readyImage(t *testing.T, svc *Service, ctx context.Context, owner int64, w, h int) store.Media {
	t.Helper()
	up, err := svc.CreateUpload(ctx, owner, PurposeTweetImage)
	if err != nil {
		t.Fatal(err)
	}
	// 單色圖壓縮後很小，可以在測試的大小上限內測大尺寸
	img := image.NewGray(image.Rect(0, 0, w, h))
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	if code := post(t, up, b.Bytes()); code != http.StatusNoContent {
		t.Fatalf("upload status = %d (%d bytes)", code, b.Len())
	}
	m, err := svc.CompleteUpload(ctx, owner, up.Media.ID)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func publicStatus(t *testing.T, url string) int {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestTweetImageFlow(t *testing.T) {
	svc, ctx, _ := setup(t)

	m := readyImage(t, svc, ctx, 1, 3000, 1000)
	if m.Purpose != PurposeTweetImage || m.State != StateReady || m.Width != 2048 || m.Height != 683 {
		t.Fatalf("media = %+v, want 2048x683 tweet image", m)
	}
	url := svc.URL(m)
	if !strings.Contains(url, "/"+ImagePrefix) {
		t.Errorf("url = %s, want under %s", url, ImagePrefix)
	}
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if res.StatusCode != http.StatusOK || err != nil || format != "jpeg" || cfg.Width != 2048 || cfg.Height != 683 {
		t.Fatalf("GET %s = %d, %s %dx%d (%v)", url, res.StatusCode, format, cfg.Width, cfg.Height, err)
	}

	small := readyImage(t, svc, ctx, 1, 300, 200)
	if small.Width != 300 || small.Height != 200 {
		t.Errorf("small image = %dx%d, want unchanged 300x200", small.Width, small.Height)
	}

	got, err := svc.BatchGet(ctx, []int64{small.ID, 999, m.ID, small.ID})
	if err != nil || len(got) != 2 || got[0].ID != small.ID || got[1].ID != m.ID {
		t.Fatalf("BatchGet = %+v, %v", got, err)
	}
	if _, err := svc.BatchGet(ctx, make([]int64, MaxBatchSize+1)); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("oversized batch: err = %v", err)
	}
}

func TestTweetImageLifecycle(t *testing.T) {
	svc, ctx, _ := setup(t)
	const tweetID = 777

	attached := readyImage(t, svc, ctx, 1, 50, 50)
	unused := readyImage(t, svc, ctx, 1, 50, 50)
	others := readyImage(t, svc, ctx, 2, 50, 50)
	avatarUp, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	post(t, avatarUp, photo(t, 50, 50))
	avatar, err := svc.CompleteUpload(ctx, 1, avatarUp.Media.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 別人的圖片不會被附加；重複處理同一事件沒有影響
	for range 2 {
		if err := svc.AttachToTweet(ctx, 1, tweetID, []int64{attached.ID, others.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if m, _ := svc.Get(ctx, others.ID); m.TweetID.Valid {
		t.Errorf("other user's media attached: %+v", m)
	}
	// 已附加的不能再附加到別的貼文
	if err := svc.AttachToTweet(ctx, 1, tweetID+1, []int64{attached.ID}); err != nil {
		t.Fatal(err)
	}
	if m, _ := svc.Get(ctx, attached.ID); m.TweetID.Int64 != tweetID {
		t.Errorf("attached media tweet_id = %+v, want %d", m.TweetID, tweetID)
	}

	// 24 小時（這裡 1 小時）沒有用在貼文上的貼文圖片會被清除；頭像與已附加的保留
	svc.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	n, err := svc.SweepExpired(ctx, time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("SweepExpired = %d, %v; want 2 (unused, others)", n, err)
	}
	for _, m := range []store.Media{unused, others} {
		if _, err := svc.Get(ctx, m.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("unused media %d: err = %v", m.ID, err)
		}
		if code := publicStatus(t, svc.URL(m)); code == http.StatusOK {
			t.Errorf("unused media %d still served", m.ID)
		}
	}
	for _, m := range []store.Media{attached, avatar} {
		if _, err := svc.Get(ctx, m.ID); err != nil {
			t.Errorf("media %d should be kept: %v", m.ID, err)
		}
	}

	// 刪除貼文：只有作者本人的事件會刪除，且可重複執行
	if n, err := svc.DeleteTweetMedia(ctx, 2, tweetID); err != nil || n != 0 {
		t.Errorf("delete by other owner = %d, %v", n, err)
	}
	for i, want := range []int{1, 0} {
		if n, err := svc.DeleteTweetMedia(ctx, 1, tweetID); err != nil || n != want {
			t.Errorf("delete #%d = %d, %v; want %d", i, n, err, want)
		}
	}
	if code := publicStatus(t, svc.URL(attached)); code == http.StatusOK {
		t.Errorf("deleted tweet's image still served")
	}
	if code := publicStatus(t, svc.URL(avatar)); code != http.StatusOK {
		t.Errorf("avatar GET = %d, want 200", code)
	}
}

func TestDeleteProfileMedia(t *testing.T) {
	svc, ctx, _ := setup(t)
	upload := func(owner int64, purpose int16, w, h int) store.Media {
		t.Helper()
		up, err := svc.CreateUpload(ctx, owner, purpose)
		if err != nil {
			t.Fatal(err)
		}
		post(t, up, photo(t, w, h))
		m, err := svc.CompleteUpload(ctx, owner, up.Media.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	avatar := upload(1, PurposeAvatar, 50, 50)
	banner := upload(1, PurposeBanner, 300, 100)
	image := readyImage(t, svc, ctx, 1, 50, 50)

	// 別人的事件、不是頭像或封面的媒體：不動作
	for _, c := range []struct{ owner, id int64 }{{2, avatar.ID}, {1, image.ID}, {1, 424242}} {
		if ok, err := svc.DeleteProfileMedia(ctx, c.owner, c.id); err != nil || ok {
			t.Errorf("DeleteProfileMedia(%d, %d) = %v, %v; want no-op", c.owner, c.id, ok, err)
		}
	}
	if code := publicStatus(t, svc.URL(image)); code != http.StatusOK {
		t.Errorf("tweet image GET = %d, want 200", code)
	}
	for _, m := range []store.Media{avatar, banner} {
		// 可重複執行（at-least-once）
		for i, want := range []bool{true, false} {
			if ok, err := svc.DeleteProfileMedia(ctx, 1, m.ID); err != nil || ok != want {
				t.Errorf("delete media %d #%d = %v, %v; want %v", m.ID, i, ok, err, want)
			}
		}
		if _, err := svc.Get(ctx, m.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("media %d: err = %v, want ErrNotFound", m.ID, err)
		}
		if code := publicStatus(t, svc.URL(m)); code == http.StatusOK {
			t.Errorf("media %d still served", m.ID)
		}
	}
}
