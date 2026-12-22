//go:build apitest

package apitest

import (
	"testing"

	"connectrpc.com/connect"

	"github.com/jerrywei17/twitterlike/backend/apitest/harness"
	authv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
)

func TestRegisterAndVerifyEmail(t *testing.T) {
	f := harness.Feature(t, "帳號", "註冊、驗證 email 後才能發文")
	var u *harness.User
	f.Step("註冊", func(s *harness.S) { u = s.RegisterUser("newbie") })
	f.Step("驗證前發文被拒", func(s *harness.S) {
		_, err := s.As(u).Tweet.CreateTweet(s.Ctx(), &tweetv1.CreateTweetRequest{Text: "太早了"})
		s.ExpectCode(err, connect.CodePermissionDenied, "未驗證時發文")
	})
	f.Step("以信中的驗證碼驗證 email", func(s *harness.S) { s.VerifyEmail(u) })
	f.Step("帳號顯示已驗證", func(s *harness.S) {
		acc, err := s.As(u).Auth.GetAccount(s.Ctx(), &authv1.GetAccountRequest{})
		s.Must(err, "讀取帳號")
		if !acc.GetEmailVerified() {
			s.Fatalf("email_verified = false")
		}
	})
	f.Step("驗證後可以發文", func(s *harness.S) {
		_, err := s.As(u).Tweet.CreateTweet(s.Ctx(), &tweetv1.CreateTweetRequest{Text: "第一則貼文"})
		s.Must(err, "發文")
	})
}

func TestPasswordReset(t *testing.T) {
	f := harness.Feature(t, "帳號", "以信中的連結重設密碼")
	var u *harness.User
	const newPassword = "a brand new passphrase"
	f.Step("建立使用者", func(s *harness.S) { u = s.NewUser("forgetful") })
	f.Step("申請重設密碼", func(s *harness.S) {
		_, err := s.Anon().Auth.RequestPasswordReset(s.Ctx(), &authv1.RequestPasswordResetRequest{Email: u.Email})
		s.Must(err, "申請重設密碼")
	})
	f.Step("以信中的 token 設定新密碼", func(s *harness.S) {
		token := s.MailMatch(u.Email, harness.ResetToken, "重設密碼")
		_, err := s.Anon().Auth.ResetPassword(s.Ctx(), &authv1.ResetPasswordRequest{Token: token, NewPassword: newPassword})
		s.Must(err, "重設密碼")
	})
	f.Step("舊密碼不能登入", func(s *harness.S) {
		_, err := s.Anon().Auth.Login(s.Ctx(), &authv1.LoginRequest{Email: u.Email, Password: u.Password})
		s.ExpectCode(err, connect.CodeUnauthenticated, "以舊密碼登入")
	})
	f.Step("新密碼可以登入", func(s *harness.S) {
		_, err := s.Anon().Auth.Login(s.Ctx(), &authv1.LoginRequest{Email: u.Email, Password: newPassword})
		s.Must(err, "以新密碼登入")
	})
	f.Step("重設前的 refresh token 失效", func(s *harness.S) {
		_, err := s.Anon().Auth.RefreshToken(s.Ctx(), &authv1.RefreshTokenRequest{RefreshToken: u.RefreshToken})
		s.ExpectCode(err, connect.CodeUnauthenticated, "以舊的 refresh token 換發")
	})
}
