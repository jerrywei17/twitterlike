// authctl 是 auth 服務的維運指令。
//
//	DATABASE_URL=... authctl admin grant <email>
//	DATABASE_URL=... authctl admin revoke <email>
//
// 管理者身分在下次簽發 access token（重新登入或換發）時生效。
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/twitterlike/backend/libs/pgxutil"
	"github.com/twitterlike/backend/services/auth/internal/service"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "authctl:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 3 || args[0] != "admin" || (args[1] != "grant" && args[1] != "revoke") {
		return fmt.Errorf("usage: authctl admin grant|revoke <email>")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	ctx := context.Background()
	pool, err := pgxutil.NewPool(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := service.SetAdmin(ctx, pool, args[2], args[1] == "grant"); err != nil {
		return err
	}
	fmt.Printf("%s: admin %sed\n", args[2], map[string]string{"grant": "grant", "revoke": "revok"}[args[1]])
	return nil
}
