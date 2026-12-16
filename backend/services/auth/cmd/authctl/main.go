// authctl 是 auth 服務的維運指令。
//
//	DATABASE_URL=... authctl admin grant <email>
//	DATABASE_URL=... authctl admin revoke <email>
//	DATABASE_URL=... authctl suspensions republish
//
// 管理者身分在下次簽發 access token（重新登入或換發）時生效。
//
// suspensions republish 為目前停權中的帳號重新發出 AccountSuspended（寫入 outbox，由執行中的 auth 送出），
// 讓 graph、dm、notification 等服務補齊停權副本。事件 ID 的節點預設為 1023（NODE_ID），不可與執行中的 auth 相同。
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/jerrywei17/twitterlike/backend/libs/idgen"
	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
	"github.com/jerrywei17/twitterlike/backend/services/auth/internal/service"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "authctl:", err)
		os.Exit(1)
	}
}

const usage = "usage: authctl admin grant|revoke <email> | authctl suspensions republish"

func run(args []string) error {
	admin := len(args) == 3 && args[0] == "admin" && (args[1] == "grant" || args[1] == "revoke")
	republish := len(args) == 2 && args[0] == "suspensions" && args[1] == "republish"
	if !admin && !republish {
		return errors.New(usage)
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
	if republish {
		node := int64(idgen.MaxNode)
		if v := os.Getenv("NODE_ID"); v != "" {
			if node, err = strconv.ParseInt(v, 10, 64); err != nil {
				return fmt.Errorf("NODE_ID: %w", err)
			}
		}
		ids, err := idgen.New(node)
		if err != nil {
			return err
		}
		n, err := service.RepublishSuspensions(ctx, pool, ids)
		if err != nil {
			return err
		}
		fmt.Printf("republished %d suspension(s)\n", n)
		return nil
	}
	if err := service.SetAdmin(ctx, pool, args[2], args[1] == "grant"); err != nil {
		return err
	}
	fmt.Printf("%s: admin %sed\n", args[2], map[string]string{"grant": "grant", "revoke": "revok"}[args[1]])
	return nil
}
