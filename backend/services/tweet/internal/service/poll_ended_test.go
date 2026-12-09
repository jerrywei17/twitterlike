package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
)

func pollEndedEvents(t *testing.T, svc *Service) []*eventsv1.PollEnded {
	t.Helper()
	rows, err := svc.pool.Query(context.Background(),
		`SELECT key, payload FROM outbox WHERE event_type = 'twitterlike.events.v1.PollEnded' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []*eventsv1.PollEnded
	for rows.Next() {
		var key, payload []byte
		if err := rows.Scan(&key, &payload); err != nil {
			t.Fatal(err)
		}
		ev := &eventsv1.PollEnded{}
		if err := proto.Unmarshal(payload, ev); err != nil {
			t.Fatal(err)
		}
		if string(key) != "1" {
			t.Errorf("key = %q, want author 1", key)
		}
		out = append(out, ev)
	}
	return out
}

func TestEmitEndedPolls(t *testing.T) {
	svc, ctx := newSvc(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	post := func(minutes int32) int64 {
		t.Helper()
		v, err := svc.Post(ctx, 1, Draft{Text: "q", Poll: &PollInput{Options: []string{"a", "b"}, DurationMinutes: minutes}})
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	voted := post(60)
	empty := post(60)
	deleted := post(60)
	later := post(120)
	for _, u := range []int64{3, 2} {
		if _, err := svc.Vote(ctx, u, voted, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Delete(ctx, 1, deleted); err != nil {
		t.Fatal(err)
	}
	emit := func() int {
		t.Helper()
		n, err := svc.EmitEndedPolls(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	if n := emit(); n != 0 {
		t.Errorf("before end: emitted %d", n)
	}
	now = now.Add(time.Hour)
	if n := emit(); n != 2 {
		t.Errorf("at end: emitted %d, want 2", n)
	}
	if n := emit(); n != 0 {
		t.Errorf("again: emitted %d, want 0", n)
	}
	evs := pollEndedEvents(t, svc)
	byTweet := map[int64]*eventsv1.PollEnded{}
	for _, e := range evs {
		byTweet[e.GetTweetId()] = e
	}
	if len(evs) != 2 || byTweet[voted] == nil || byTweet[empty] == nil {
		t.Fatalf("events = %v", evs)
	}
	if e := byTweet[voted]; !slices.Equal(e.GetVoterIds(), []int64{2, 3}) || e.GetAuthorId() != 1 || !e.GetEndTime().AsTime().Equal(now) {
		t.Errorf("voted poll event = %v", e)
	}
	if e := byTweet[empty]; len(e.GetVoterIds()) != 0 {
		t.Errorf("empty poll voters = %v", e.GetVoterIds())
	}

	// 投票者多時分批
	if _, err := svc.pool.Exec(ctx, `INSERT INTO poll_votes (tweet_id, user_id, position, created_at)
		SELECT $1, g, 1, now() FROM generate_series(100, 100 + $2::INT) g`, later, MaxPollEndedVoters); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if n := emit(); n != 1 {
		t.Errorf("later: emitted %d", n)
	}
	evs = pollEndedEvents(t, svc)[2:]
	if len(evs) != 2 || len(evs[0].GetVoterIds()) != MaxPollEndedVoters || !slices.Equal(evs[1].GetVoterIds(), []int64{100 + MaxPollEndedVoters}) {
		t.Errorf("chunks = %d events (%d, %d voters)", len(evs), len(evs[0].GetVoterIds()), len(evs[len(evs)-1].GetVoterIds()))
	}
	if evs[0].GetEventId() == evs[1].GetEventId() {
		t.Error("chunks share an event id")
	}
}
