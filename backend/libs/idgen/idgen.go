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
type Generator struct {
	mu     sync.Mutex
	node   int64
	lastMs int64
	seq    int64
	now    func() time.Time
}

// New 建立節點編號為 node（0–1023）的產生器。同一時間內每個執行個體的 node 必須唯一。
func New(node int64) (*Generator, error) {
	if node < 0 || node > MaxNode {
		return nil, fmt.Errorf("idgen: node %d out of range [0, %d]", node, MaxNode)
	}
	return &Generator{node: node, now: time.Now}, nil
}

var ErrClockBackwards = errors.New("idgen: clock moved backwards")

// Next 回傳下一個 ID。同一毫秒序號用盡時會等到下一毫秒；
// 時鐘倒退超過 5ms 時回傳 ErrClockBackwards，小幅倒退則等待追上。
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

func (g *Generator) sinceEpoch() int64 {
	return g.now().Sub(Epoch).Milliseconds()
}

// Time 回傳 ID 內含的產生時間。
func Time(id int64) time.Time {
	return Epoch.Add(time.Duration(id>>(nodeBits+seqBits)) * time.Millisecond)
}
