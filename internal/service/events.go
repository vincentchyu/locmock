package service

import (
	"sync"
)

// SSEMessage 表示向订阅客户端推送的一条服务端事件。
type SSEMessage struct {
	Event string
	Data  any
}

// EventBroker 负责管理多路 SSE 订阅者并广播设备与健康检查事件。
type EventBroker struct {
	mu          sync.RWMutex
	nextID      uint64
	subscribers map[uint64]chan SSEMessage
}

// NewEventBroker 创建事件广播器。
func NewEventBroker() *EventBroker {
	return &EventBroker{
		subscribers: make(map[uint64]chan SSEMessage),
	}
}

// Subscribe 注册一个新的订阅通道并返回取消订阅函数。
func (b *EventBroker) Subscribe() (<-chan SSEMessage, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.nextID++
	id := b.nextID
	ch := make(chan SSEMessage, 64)
	b.subscribers[id] = ch

	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if existing, ok := b.subscribers[id]; ok {
			delete(b.subscribers, id)
			close(existing)
		}
	}
}

// Publish 非阻塞地向所有活跃订阅者广播事件。
func (b *EventBroker) Publish(event string, data any) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	msg := SSEMessage{Event: event, Data: data}
	for _, ch := range b.subscribers {
		select {
		case ch <- msg:
		default:
			// 慢客户端缓冲区满时跳过本次推送，防止阻塞核心业务调度。
		}
	}
}
