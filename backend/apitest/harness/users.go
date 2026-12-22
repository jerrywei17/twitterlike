package harness

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"connectrpc.com/connect"

	authv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1"
	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
)

// Password 是測試使用者的密碼。
const Password = "correct horse battery staple"

// User 是測試中建立的使用者。
type User struct {
	Name         string
	ID           int64
	Email        string
	Password     string
	Token        string // access token
	RefreshToken string
}

// RegisterUser 註冊一個使用者（尚未驗證 email）。email 每次不同：name-<亂數>@example.com。
func (s *S) RegisterUser(name string) *User {
	s.f.t.Helper()
	var b [4]byte
	_, _ = rand.Read(b[:])
	u := &User{Name: name, Email: fmt.Sprintf("%s-%s@example.com", name, hex.EncodeToString(b[:])), Password: Password}
	resp, err := s.Anon().Auth.Register(s.Ctx(), &authv1.RegisterRequest{Email: u.Email, Password: u.Password})
	s.Must(err, "註冊 "+name)
	u.ID, u.Token, u.RefreshToken = resp.GetUserId(), resp.GetTokens().GetAccessToken(), resp.GetTokens().GetRefreshToken()
	return u
}

// VerifyEmail 從信箱取得驗證碼並驗證 email，再換發 token（新的 access token 帶有已驗證的身分）。
func (s *S) VerifyEmail(u *User) {
	s.f.t.Helper()
	code := s.MailMatch(u.Email, verifyCode, "驗證碼")
	_, err := s.As(u).Auth.VerifyEmail(s.Ctx(), &authv1.VerifyEmailRequest{Code: code})
	s.Must(err, "驗證 email")
	s.Refresh(u)
}

// Refresh 以 refresh token 換發 token。
func (s *S) Refresh(u *User) {
	s.f.t.Helper()
	resp, err := s.Anon().Auth.RefreshToken(s.Ctx(), &authv1.RefreshTokenRequest{RefreshToken: u.RefreshToken})
	s.Must(err, "換發 token")
	u.Token, u.RefreshToken = resp.GetTokens().GetAccessToken(), resp.GetTokens().GetRefreshToken()
}

// NewUser 註冊並驗證一個使用者，等到它的個人檔案建立（user 服務消費 UserRegistered）後才回傳。
func (s *S) NewUser(name string) *User {
	s.f.t.Helper()
	u := s.RegisterUser(name)
	s.VerifyEmail(u)
	s.Eventually(10*time.Second, name+" 的個人檔案建立", func() (bool, string) {
		_, err := s.As(u).User.GetProfile(s.Ctx(), &userv1.GetProfileRequest{UserId: u.ID})
		return err == nil, fmt.Sprint(err)
	})
	return u
}

// Follow 讓 follower 追蹤 target。graph 服務消費 UserRegistered 之前追蹤會得到 NOT_FOUND，這時重試。
func (s *S) Follow(follower, target *User) {
	s.f.t.Helper()
	s.Eventually(10*time.Second, follower.Name+" 追蹤 "+target.Name, func() (bool, string) {
		_, err := s.As(follower).Graph.Follow(s.Ctx(), &graphv1.FollowRequest{UserId: target.ID})
		if connect.CodeOf(err) == connect.CodeNotFound {
			return false, err.Error()
		}
		s.Must(err, follower.Name+" 追蹤 "+target.Name)
		return true, ""
	})
}

var (
	verifyCode = regexp.MustCompile(`\b(\d{6})\b`)
	// ResetToken 比對重設密碼信中連結的 token。
	ResetToken = regexp.MustCompile(`[?&]token=([^\s&"<>]+)`)
)

// MailMatch 等待寄給 to、內容符合 re 的最新一封信，回傳 re 的第一個子群組（已做 URL 解碼）。
func (s *S) MailMatch(to string, re *regexp.Regexp, what string) string {
	s.f.t.Helper()
	var got string
	s.Eventually(10*time.Second, "收到"+what+"信", func() (bool, string) {
		v, err := findMail(to, re)
		if err != nil {
			return false, err.Error()
		}
		got = v
		return v != "", "信箱中沒有符合的信"
	})
	return got
}

func findMail(to string, re *regexp.Regexp) (string, error) {
	base := envOr(EnvMailpit, "http://localhost:8025")
	var list struct {
		Messages []struct{ ID string } `json:"messages"`
	}
	if err := getJSON(base+"/api/v1/search?query="+url.QueryEscape(`to:"`+to+`"`), &list); err != nil {
		return "", err
	}
	for _, m := range list.Messages { // 新到舊
		var msg struct{ Text string }
		if err := getJSON(base+"/api/v1/message/"+url.PathEscape(m.ID), &msg); err != nil {
			return "", err
		}
		if sub := re.FindStringSubmatch(msg.Text); len(sub) > 1 {
			v, err := url.QueryUnescape(sub[1])
			if err != nil {
				return sub[1], nil
			}
			return v, nil
		}
	}
	return "", nil
}

func getJSON(u string, out any) error {
	resp, err := httpClient.Get(u)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
