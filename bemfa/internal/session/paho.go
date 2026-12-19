package session

import (
	"context"
	"errors"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type pahoBroker struct {
	mu     sync.RWMutex
	client mqtt.Client
}

// NewPahoBroker returns a Broker adapter backed by paho.mqtt.golang.
func NewPahoBroker() Broker {
	return &pahoBroker{}
}

func (b *pahoBroker) Connect(ctx context.Context, opts ConnectOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	clientOpts := mqtt.NewClientOptions().
		AddBroker(opts.Server).
		SetClientID(opts.Token).
		SetOrderMatters(false).
		SetConnectRetry(opts.Retry).
		SetAutoReconnect(opts.Retry)

	if opts.RetryInterval > 0 {
		clientOpts.SetConnectRetryInterval(opts.RetryInterval)
	}

	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return context.DeadlineExceeded
		}
		clientOpts.SetConnectTimeout(remaining)
	}

	if opts.OnConnect != nil {
		onConnect := opts.OnConnect
		clientOpts.SetOnConnectHandler(func(_ mqtt.Client) {
			onConnect()
		})
	}

	if opts.OnReconnecting != nil {
		onReconnecting := opts.OnReconnecting
		clientOpts.SetReconnectingHandler(func(_ mqtt.Client, _ *mqtt.ClientOptions) {
			onReconnecting()
		})
	}

	if opts.OnConnectionLost != nil {
		onConnectionLost := opts.OnConnectionLost
		clientOpts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			onConnectionLost(err)
		})
	}

	client := mqtt.NewClient(clientOpts)

	b.mu.Lock()
	b.client = client
	b.mu.Unlock()

	token := client.Connect()
	select {
	case <-token.Done():
		if err := token.Error(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		return nil
	case <-ctx.Done():
		client.Disconnect(0)
		return ctx.Err()
	}
}

func (b *pahoBroker) Subscribe(ctx context.Context, topic string, handler MessageHandler) error {
	c := b.getClient()
	if c == nil {
		return errors.New("mqtt client is not connected")
	}

	token := c.Subscribe(topic, byte(0), func(_ mqtt.Client, m mqtt.Message) {
		handler(Message{
			Topic:   m.Topic(),
			Payload: m.Payload(),
		})
	})
	return waitToken(ctx, token)
}

func (b *pahoBroker) Unsubscribe(ctx context.Context, topics ...string) error {
	c := b.getClient()
	if c == nil {
		return errors.New("mqtt client is not connected")
	}

	token := c.Unsubscribe(topics...)
	return waitToken(ctx, token)
}

func (b *pahoBroker) Disconnect(quiesce time.Duration) {
	c := b.getClient()
	if c == nil {
		return
	}

	ms := uint(max(quiesce.Milliseconds(), 0))
	c.Disconnect(ms)
}

func (b *pahoBroker) getClient() mqtt.Client {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.client
}

func waitToken(ctx context.Context, token mqtt.Token) error {
	select {
	case <-token.Done():
		return token.Error()
	case <-ctx.Done():
		return ctx.Err()
	}
}
