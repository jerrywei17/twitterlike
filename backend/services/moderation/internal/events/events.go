// Package events 處理其他服務的事件：帳號刪除時清除與他有關的案件與檢舉。
package events

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/services/moderation/internal/service"
)

const TopicAuthEvents = "auth.events.v1"

func Handlers(svc *service.Service) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		string(proto.MessageName(&eventsv1.UserDeleted{})): func(ctx context.Context, e consumer.Event) error {
			var ev eventsv1.UserDeleted
			if err := proto.Unmarshal(e.Payload, &ev); err != nil {
				return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
			}
			return svc.DeleteUser(ctx, ev.GetUserId())
		},
	}
}
