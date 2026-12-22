// Package apitest 是 API 回歸測試：每個測試是一個完整功能，經 gateway 呼叫真的服務，
// 一個功能是一條 trace，testboard 顯示它經過的每個服務與事件。
//
// 測試檔使用 build tag apitest，平常的 go test ./... 不會執行。執行方式（需要本機服務都已啟動）：
//
//	make apitest                      # 經 testboardctl，結果記錄到 testboard
//	go test -tags apitest ./apitest/  # 直接執行，不記錄
//
// 撰寫方式見 harness 套件。
package apitest
