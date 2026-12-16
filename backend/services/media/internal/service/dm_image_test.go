package service

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/services/media/internal/store"
)

func readyDMImage(t *testing.T, svc *Service, owner int64) store.Media {
	t.Helper()
	ctx := t.Context()
	up, err := svc.CreateUpload(ctx, owner, PurposeDMImage)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 300, 200)), nil); err != nil {
		t.Fatal(err)
	}
	if code := post(t, up, b.Bytes()); code != http.StatusNoContent {
		t.Fatalf("upload status = %d", code)
	}
	m, err := svc.CompleteUpload(ctx, owner, up.Media.ID)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// 私訊圖片不公開：只能以簽章網址讀取，網址在同一時段內相同，過期或被竄改後無法讀取。
func TestDMImagePrivateURL(t *testing.T) {
	svc, _, endpoint := setup(t)
	m := readyDMImage(t, svc, 1)
	if m.Width != 300 || m.Height != 200 {
		t.Errorf("size = %dx%d", m.Width, m.Height)
	}

	u := svc.URL(m)
	if !strings.HasPrefix(u, endpoint+"/") || !strings.Contains(u, "X-Amz-Signature=") {
		t.Fatalf("url = %q", u)
	}
	if code := publicStatus(t, u); code != http.StatusOK {
		t.Errorf("signed GET = %d, want 200", code)
	}
	unsigned := u[:strings.Index(u, "?")]
	if code := publicStatus(t, unsigned); code != http.StatusForbidden {
		t.Errorf("unsigned GET = %d, want 403", code)
	}
	flipped := "0"
	if strings.HasSuffix(u, "0") {
		flipped = "1"
	}
	if code := publicStatus(t, u[:len(u)-1]+flipped); code == http.StatusOK {
		t.Errorf("tampered GET = %d", code)
	}

	// 同一時段內網址相同；下一個時段不同
	base := time.Now().Truncate(DMURLWindow)
	svc.now = func() time.Time { return base.Add(time.Minute) }
	a := svc.URL(m)
	svc.now = func() time.Time { return base.Add(DMURLWindow - time.Second) }
	if b := svc.URL(m); b != a {
		t.Errorf("url changed within window")
	}
	svc.now = func() time.Time { return base.Add(DMURLWindow) }
	if b := svc.URL(m); b == a {
		t.Errorf("url unchanged across windows")
	}

	// 簽章時間太早（已過期）：無法讀取
	svc.now = func() time.Time { return time.Now().Add(-DMURLExpiry - DMURLWindow) }
	if code := publicStatus(t, svc.URL(m)); code != http.StatusForbidden {
		t.Errorf("expired GET = %d, want 403", code)
	}
}

// 私訊圖片：用在訊息後保留；沒有用上的過期清除；對話任一方刪除帳號時刪除。
func TestDMImageLifecycle(t *testing.T) {
	svc, ctx, _ := setup(t)
	used := readyDMImage(t, svc, 1)
	unused := readyDMImage(t, svc, 1)
	toThird := readyDMImage(t, svc, 1)
	tweetImg := readyImage(t, svc, ctx, 1, 20, 20)

	for range 2 { // 重複處理同一事件
		if err := svc.AttachToDirectMessage(ctx, 1, 2, 0, 100, []int64{used.ID, tweetImg.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.AttachToDirectMessage(ctx, 1, 3, 0, 101, []int64{toThird.ID}); err != nil {
		t.Fatal(err)
	}
	// 別人的、已用過的不會被附加
	if err := svc.AttachToDirectMessage(ctx, 9, 2, 0, 102, []int64{unused.ID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AttachToDirectMessage(ctx, 1, 2, 0, 103, []int64{used.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Get(ctx, used.ID); got.DmMessageID.Int64 != 100 || got.DmPeerID.Int64 != 2 {
		t.Errorf("used = %+v", got)
	}

	svc.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if _, err := svc.SweepExpired(ctx, 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, unused.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("unused dm image after sweep: %v", err)
	}
	if _, err := svc.Get(ctx, used.ID); err != nil {
		t.Errorf("used dm image swept: %v", err)
	}
	if _, err := svc.Get(ctx, tweetImg.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("tweet image attached to dm should not count as used: %v", err)
	}

	// 收件者 2 刪除帳號：1 傳給 2 的圖片刪除，傳給 3 的保留
	if _, err := svc.PurgeUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, used.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("image sent to deleted user: %v", err)
	}
	if _, err := svc.store.Get(ctx, objectKey(used.ID, used.Purpose), maxUpload); err == nil {
		t.Errorf("object of image sent to deleted user still exists")
	}
	if _, err := svc.Get(ctx, toThird.ID); err != nil {
		t.Errorf("image sent to someone else: %v", err)
	}
}

// 收回私訊：只刪除該訊息、傳送者自己的圖片。
func TestDeleteDirectMessageMedia(t *testing.T) {
	svc, ctx, _ := setup(t)
	a := readyDMImage(t, svc, 1)
	b := readyDMImage(t, svc, 1)
	if err := svc.AttachToDirectMessage(ctx, 1, 2, 0, 100, []int64{a.ID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AttachToDirectMessage(ctx, 1, 2, 0, 101, []int64{b.ID}); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.DeleteDirectMessageMedia(ctx, 2, 100); err != nil || n != 0 { // 不是傳送者
		t.Fatalf("other sender: %d, %v", n, err)
	}
	for range 2 { // 可重複執行
		if _, err := svc.DeleteDirectMessageMedia(ctx, 1, 100); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Get(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("unsent image: %v", err)
	}
	if _, err := svc.store.Get(ctx, objectKey(a.ID, a.Purpose), maxUpload); err == nil {
		t.Errorf("unsent image object still exists")
	}
	if _, err := svc.Get(ctx, b.ID); err != nil {
		t.Errorf("other message's image: %v", err)
	}
}

// 群組圖片：群組刪除時刪除群組中所有人的圖片；群組刪除之後才處理到的 DirectMessageSent 的圖片也直接刪除；
// 群組成員刪除帳號不影響別人傳到群組的圖片。
func TestDirectMessageGroupMedia(t *testing.T) {
	svc, ctx, _ := setup(t)
	a := readyDMImage(t, svc, 1)
	b := readyDMImage(t, svc, 2)
	other := readyDMImage(t, svc, 1)
	if err := svc.AttachToDirectMessage(ctx, 1, 0, 50, 100, []int64{a.ID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AttachToDirectMessage(ctx, 2, 0, 50, 101, []int64{b.ID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AttachToDirectMessage(ctx, 1, 0, 51, 102, []int64{other.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Get(ctx, a.ID); got.DmGroupID.Int64 != 50 || got.DmPeerID.Valid {
		t.Errorf("group image = %+v", got)
	}
	if _, err := svc.PurgeUser(ctx, 3); err != nil { // 群組圖片沒有 dm_peer_id
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, a.ID); err != nil {
		t.Fatalf("group image after another user's deletion: %v", err)
	}

	for range 2 { // 可重複執行
		if _, err := svc.DeleteDirectMessageGroupMedia(ctx, 50); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []store.Media{a, b} {
		if _, err := svc.Get(ctx, m.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("image %d of deleted group: %v", m.ID, err)
		}
		if _, err := svc.store.Get(ctx, objectKey(m.ID, m.Purpose), maxUpload); err == nil {
			t.Errorf("object of image %d still exists", m.ID)
		}
	}
	if _, err := svc.Get(ctx, other.ID); err != nil {
		t.Errorf("image of another group: %v", err)
	}

	late := readyDMImage(t, svc, 4)
	if err := svc.AttachToDirectMessage(ctx, 4, 0, 50, 103, []int64{late.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, late.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("image attached after group deletion: %v", err)
	}
}

// 公開與私人物件分放兩個 bucket（GCS 只能整個 bucket 設權限）：公開圖片在公開 bucket 可匿名讀取，
// 原檔與私訊圖片在私人 bucket，只能以簽章網址讀取，也不會出現在公開 bucket。
func TestSplitBuckets(t *testing.T) {
	svc, ctx, endpoint, private := setupWith(t, true)
	publicBase := svc.cfg.PublicBaseURL

	img := readyImage(t, svc, ctx, 1, 20, 20)
	if code := publicStatus(t, svc.URL(img)); code != http.StatusOK {
		t.Errorf("public image GET = %d, want 200", code)
	}
	if code := publicStatus(t, endpoint+"/"+private+"/"+objectKey(img.ID, img.Purpose)); code == http.StatusOK {
		t.Errorf("public image also readable from private bucket")
	}

	dm := readyDMImage(t, svc, 1)
	u := svc.URL(dm)
	if !strings.HasPrefix(u, endpoint+"/"+private+"/") {
		t.Fatalf("dm url = %q, want private bucket", u)
	}
	if code := publicStatus(t, u); code != http.StatusOK {
		t.Errorf("signed dm GET = %d, want 200", code)
	}
	if code := publicStatus(t, u[:strings.Index(u, "?")]); code != http.StatusForbidden {
		t.Errorf("unsigned dm GET = %d, want 403", code)
	}
	if code := publicStatus(t, publicBase+"/"+objectKey(dm.ID, dm.Purpose)); code == http.StatusOK {
		t.Errorf("dm image readable from public bucket")
	}

	// 原檔（uploads/）在私人 bucket
	up, err := svc.CreateUpload(ctx, 1, PurposeAvatar)
	if err != nil {
		t.Fatal(err)
	}
	if code := post(t, up, photo(t, 10, 10)); code != http.StatusNoContent {
		t.Fatalf("upload status = %d", code)
	}
	if code := publicStatus(t, endpoint+"/"+private+"/"+uploadKey(up.Media.ID)); code != http.StatusForbidden {
		t.Errorf("anonymous GET of original = %d, want 403", code)
	}
	if _, err := svc.store.Get(ctx, uploadKey(up.Media.ID), maxUpload); err != nil {
		t.Errorf("original not in private bucket: %v", err)
	}
}
