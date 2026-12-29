package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const generationKey = "employee-api:employees:generation"

type EmployeeCache struct {
	client *redis.Client
}

func NewEmployeeCache(client *redis.Client) *EmployeeCache {
	return &EmployeeCache{client: client}
}

func (c *EmployeeCache) Generation(ctx context.Context) (string, error) {
	generation, err := c.client.Get(ctx, generationKey).Result()
	if !errors.Is(err, redis.Nil) {
		return generation, err
	}
	generation = uuid.NewString()
	created, err := c.client.SetNX(ctx, generationKey, generation, 0).Result()
	if err != nil || created {
		return generation, err
	}
	return c.client.Get(ctx, generationKey).Result()
}

func (c *EmployeeCache) Get(ctx context.Context, key string) ([]byte, error) {
	data, err := c.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return data, err
}

func (c *EmployeeCache) Set(ctx context.Context, key string, data []byte, ttl time.Duration) error {
	return c.client.Set(ctx, key, data, ttl).Err()
}

func (c *EmployeeCache) Invalidate(ctx context.Context) error {
	return c.client.Set(ctx, generationKey, uuid.NewString(), 0).Err()
}

type RefreshSessions struct {
	client *redis.Client
}

func NewRefreshSessions(client *redis.Client) *RefreshSessions {
	return &RefreshSessions{client: client}
}

func sessionKey(id string) string { return "employee-api:refresh:" + id }

func (s *RefreshSessions) Start(ctx context.Context, id string, ttl time.Duration) error {
	created, err := s.client.SetNX(ctx, sessionKey(id), "1", ttl).Result()
	if err == nil && !created {
		return errors.New("refresh session already exists")
	}
	return err
}

// A failed replacement write leaves the original session in place. Redis
// runs the script without interleaving any other commands.
var rotateSession = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then
    return 0
end
if not redis.call('SET', KEYS[2], '1', 'PX', ARGV[1], 'NX') then
    return redis.error_reply('replacement session already exists')
end
redis.call('DEL', KEYS[1])
return 1
`)

func (s *RefreshSessions) Rotate(ctx context.Context, oldID, newID string, ttl time.Duration) (bool, error) {
	value, err := rotateSession.Run(ctx, s.client, []string{sessionKey(oldID), sessionKey(newID)}, ttl.Milliseconds()).Int()
	return value == 1, err
}

func (s *RefreshSessions) Revoke(ctx context.Context, id string) error {
	return s.client.Del(ctx, sessionKey(id)).Err()
}
