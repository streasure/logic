package rmodel

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/streasure/util/uredis"
)

// testCache 构造测试专用 Cache（独立前缀，键在测试内自洽）。
func testCache(comp *uredis.URedisComponent, ttl time.Duration) *Cache {
	return NewCache(comp, "rmodel-test", ttl)
}

// setupCacheRedis 连接本机 Redis（DB 15 与业务错开）；不可用时跳过。
// 用后 Destroy 关闭连接。
func setupCacheRedis(t *testing.T) *uredis.URedisComponent {
	t.Helper()
	const addr = "127.0.0.1:6379"
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Skipf("local redis not available: %v", err)
	}
	_ = conn.Close()

	comp := uredis.NewRedisComponent(
		uredis.WithConfigs(map[string]uredis.URedisConfig{
			"rdb": {Network: "tcp", Address: addr, DB: 15},
		}),
		uredis.WithDialTimeout(3*time.Second),
	)
	if err := comp.Init(); err != nil {
		t.Fatalf("uredis init: %v", err)
	}
	t.Cleanup(comp.Destroy)
	return comp
}

// cleanupKeys 删除测试产生的键。
func cleanupKeys(t *testing.T, comp *uredis.URedisComponent, cache *Cache, userIds ...string) {
	t.Helper()
	client := comp.GetClient(redisName)
	for _, id := range userIds {
		_, _ = client.Del(context.Background(), cache.userKey(id))
	}
}

// TestCacheRoundtrip 写入即回读：命中内容一致、带 TTL、前缀隔离。
func TestCacheRoundtrip(t *testing.T) {
	comp := setupCacheRedis(t)
	ctx := context.Background()
	cache := testCache(comp, time.Minute)
	t.Cleanup(func() { cleanupKeys(t, comp, cache, "alice") })

	payload := []byte(`{"user_id":"alice","nickname":"Alice"}`)
	if err := cache.SetUser(ctx, "alice", payload); err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	data, hit, err := cache.GetUser(ctx, "alice")
	if err != nil || !hit {
		t.Fatalf("GetUser hit=%v err=%v, want true nil", hit, err)
	}
	if string(data) != string(payload) {
		t.Errorf("data = %s, want %s", data, payload)
	}

	// TTL 已设置（留 55s 余量防执行抖动）
	ttl, err := comp.GetClient(redisName).TTL(ctx, cache.userKey("alice"))
	if err != nil {
		t.Fatalf("TTL: %v", err)
	}
	if ttl <= 0 || ttl > time.Minute {
		t.Errorf("ttl = %s, want (0, 1m]", ttl)
	}
}

// TestCacheMiss 未命中：(nil, false, nil)，与执行失败可区分。
func TestCacheMiss(t *testing.T) {
	comp := setupCacheRedis(t)
	ctx := context.Background()
	cache := testCache(comp, time.Minute)
	t.Cleanup(func() { cleanupKeys(t, comp, cache, "nobody") })

	data, hit, err := cache.GetUser(ctx, "nobody")
	if err != nil || hit || data != nil {
		t.Fatalf("GetUser = (%q, %v, %v), want (nil, false, nil)", data, hit, err)
	}
}

// TestCacheDisabled TTL=0 关闭缓存：Set no-op、Get 恒未命中（不触 Redis 也能工作）。
func TestCacheDisabled(t *testing.T) {
	comp := setupCacheRedis(t)
	ctx := context.Background()
	cache := testCache(comp, 0)
	t.Cleanup(func() { cleanupKeys(t, comp, cache, "bob") })

	if err := cache.SetUser(ctx, "bob", []byte("x")); err != nil {
		t.Fatalf("SetUser(关闭) 应 no-op, err = %v", err)
	}
	if data, hit, err := cache.GetUser(ctx, "bob"); err != nil || hit || data != nil {
		t.Fatalf("GetUser(关闭) = (%q, %v, %v), want (nil, false, nil)", data, hit, err)
	}
}
