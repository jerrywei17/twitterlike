// Package idgen 產生 Snowflake 式 64-bit ID：
//
//	1 bit 保留(0) | 41 bits 毫秒時間（自 Epoch 起） | 10 bits 節點 | 12 bits 序號
//
// ID 依時間遞增，可直接當作分頁游標。41 bits 毫秒約可用 69 年。
package idgen

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// Epoch 是 ID 的時間起點，一旦上線就不可更改。
var Epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	nodeBits = 10
	seqBits  = 12
	MaxNode  = 1<<nodeBits - 1
	maxSeq   = 1<<seqBits - 1
	timeMask = 1<<41 - 1
)

// Generator 可安全地被多個 goroutine 同時使用。
//
// 時間以建立當下的系統時間為起點，之後的經過時間取自單調時鐘（monotonic clock）。
// 系統時間被 NTP 或 WSL／VM 的時間同步往回調時，ID 仍持續遞增，不會因此失敗；
// 代價是執行期間與系統時間可能有些微偏差（只影響 ID 內含的時間，不影響唯一性）。
type Generator struct {
	mu     sync.Mutex
	node   int64
	lastMs int64
	seq    int64
	// start 帶有單調時鐘讀數；startOffset 是 start 距 Epoch 的時間（依系統時間）。
	start       time.Time
	startOffset time.Duration
	now         func() time.Time
}

// New 建立節點編號為 node（0–1023）的產生器。同一時間內每個執行個體的 node 必須唯一。
func New(node int64) (*Generator, error) {
	if node < 0 || node > MaxNode {
		return nil, fmt.Errorf("idgen: node %d out of range [0, %d]", node, MaxNode)
	}
	start := time.Now()
	return &Generator{node: node, start: start, startOffset: start.Sub(Epoch), now: time.Now}, nil
}

var ErrClockBackwards = errors.New("idgen: clock moved backwards")

// Next 回傳下一個 ID。同一毫秒序號用盡時會等到下一毫秒。
// 時間倒退超過 5ms 時回傳 ErrClockBackwards，小幅倒退則等待追上
// （使用單調時鐘時不會發生；保留作為防護，也讓測試可以注入時間）。
func (g *Generator) Next() (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ms := g.sinceEpoch()
	if ms < g.lastMs {
		if g.lastMs-ms > 5 {
			return 0, ErrClockBackwards
		}
		for ms < g.lastMs {
			time.Sleep(time.Millisecond)
			ms = g.sinceEpoch()
		}
	}
	if ms == g.lastMs {
		g.seq = (g.seq + 1) & maxSeq
		if g.seq == 0 {
			for ms <= g.lastMs {
				ms = g.sinceEpoch()
			}
		}
	} else {
		g.seq = 0
	}
	g.lastMs = ms
	return (ms&timeMask)<<(nodeBits+seqBits) | g.node<<seqBits | g.seq, nil
}

// sinceEpoch 是距 Epoch 的毫秒數。兩個 time.Time 都帶單調時鐘讀數時，Sub 以單調時鐘計算。
func (g *Generator) sinceEpoch() int64 {
	return (g.startOffset + g.now().Sub(g.start)).Milliseconds()
}

// Time 回傳 ID 內含的產生時間。
func Time(id int64) time.Time {
	return Epoch.Add(time.Duration(id>>(nodeBits+seqBits)) * time.Millisecond)
}

// MinID 回傳時間 t 之後（含）產生的 ID 的下限，可用來以 ID 範圍查詢某段時間內的資料。t 早於 Epoch 時回傳 0。
func MinID(t time.Time) int64 {
	ms := t.Sub(Epoch).Milliseconds()
	if ms < 0 {
		return 0
	}
	return ms << (nodeBits + seqBits)
}
