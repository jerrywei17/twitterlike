// testboardctl 執行 API 回歸測試（backend/apitest）並把結果記錄到 testboard。
//
//	testboardctl run [-env local] [-run 正規式] [-testboard URL] [-gateway URL] [-mailpit URL]
//
// 在 backend 目錄執行（make apitest）。流程：StartRun → go test -tags apitest ./apitest/
// （harness 依環境變數回報每個功能與步驟）→ FinishRun，印出結果與網址。有功能失敗時結束碼為 1。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"time"

	testboardv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1/testboardv1connect"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "run" {
		fmt.Fprintln(os.Stderr, "用法：testboardctl run [-env local] [-run 正規式] [-testboard URL] [-gateway URL] [-mailpit URL]")
		os.Exit(2)
	}
	code, err := run(os.Args[2:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "testboardctl:", err)
		os.Exit(2)
	}
	os.Exit(code)
}

func run(args []string) (int, error) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	env := fs.String("env", "local", "目標環境：local（staging 在第三階段加入）")
	filter := fs.String("run", "", "只執行名稱符合這個正規式的功能（同 go test -run）")
	board := fs.String("testboard", "http://localhost:8091", "testboard 的網址")
	gateway := fs.String("gateway", "http://localhost:8080", "gateway 的網址")
	mailpit := fs.String("mailpit", "http://localhost:8025", "Mailpit 的網址（取得驗證信）")
	pkg := fs.String("pkg", "./apitest/", "測試套件")
	_ = fs.Parse(args)

	if *env != "local" {
		return 0, fmt.Errorf("-env %s 尚未支援：目前只能對本機執行", *env)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	client := testboardv1connect.NewTestboardServiceClient(&http.Client{Timeout: 10 * time.Second}, strings.TrimRight(*board, "/"))
	started, err := client.StartRun(ctx, &testboardv1.StartRunRequest{
		Env: testboardv1.Env_ENV_LOCAL, Filter: *filter, TriggeredBy: os.Getenv("USER"),
	})
	if err != nil {
		return 0, fmt.Errorf("連不上 testboard（%s）：%w", *board, err)
	}
	fmt.Printf("執行 #%d：%s\n\n", started.GetRunId(), started.GetUrl())

	goArgs := []string{"test", "-tags", "apitest", "-count=1", "-v"}
	if *filter != "" {
		goArgs = append(goArgs, "-run", *filter)
	}
	goArgs = append(goArgs, *pkg)
	cmd := exec.CommandContext(ctx, "go", goArgs...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(),
		"TESTBOARD_URL="+*board,
		"TESTBOARD_RUN_ID="+strconv.FormatInt(started.GetRunId(), 10),
		"GATEWAY_URL="+*gateway,
		"MAILPIT_URL="+*mailpit,
	)
	testErr := cmd.Run()
	var exitErr *exec.ExitError
	if testErr != nil && !errors.As(testErr, &exitErr) {
		fmt.Fprintln(os.Stderr, "go test:", testErr)
	}

	// 中斷時也要結束這次執行，所以不用已取消的 ctx。
	finished, err := client.FinishRun(context.WithoutCancel(ctx), &testboardv1.FinishRunRequest{RunId: started.GetRunId()})
	if err != nil {
		return 0, fmt.Errorf("FinishRun：%w", err)
	}
	r := finished.GetRun()
	var passed, failed int
	for _, f := range r.GetFeatures() {
		switch f.GetStatus() {
		case testboardv1.Status_STATUS_PASSED:
			passed++
		case testboardv1.Status_STATUS_FAILED:
			failed++
			fmt.Printf("✗ %s（%s）\n  %s\n", f.GetTitle(), f.GetTestName(), f.GetFailure())
		}
	}
	fmt.Printf("\n執行 #%d：%d 通過、%d 失敗，共 %d 個功能\n%s\n", r.GetId(), passed, failed, len(r.GetFeatures()), r.GetUrl())
	if failed > 0 || testErr != nil {
		return 1, nil
	}
	return 0, nil
}
