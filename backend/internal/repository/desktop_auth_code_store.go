package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const desktopAuthCodePrefix = "desktop_auth:code:"

type desktopAuthCodeStore struct {
	redis *redis.Client
}

func NewDesktopAuthCodeStore(redisClient *redis.Client) service.DesktopAuthCodeStore {
	return &desktopAuthCodeStore{redis: redisClient}
}

func (s *desktopAuthCodeStore) Store(ctx context.Context, key string, code service.DesktopAuthCode, ttl time.Duration) error {
	payload, err := json.Marshal(code)
	if err != nil {
		return err
	}
	return s.redis.Set(ctx, desktopAuthCodePrefix+key, payload, ttl).Err()
}

func (s *desktopAuthCodeStore) Consume(ctx context.Context, key string) (*service.DesktopAuthCode, error) {
	payload, err := s.redis.GetDel(ctx, desktopAuthCodePrefix+key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var code service.DesktopAuthCode
	if err := json.Unmarshal(payload, &code); err != nil {
		return nil, err
	}
	return &code, nil
}
