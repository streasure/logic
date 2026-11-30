// Package rmodel Redis 数据访问层：用户档案缓存（cache-aside 读、写穿刷新）。
// 键前缀与 TTL 由构造显式注入，包内无配置全局态；组合根经 NewCache 下发。
package rmodel

import (
	"context"
	"fmt"
	"time"

	"github.com/streasure/util/uredis"
)

// redisName rmodel 使用的 redis 实例名（logicserver.yaml redis.instances 段键名）
const redisName = "rdb"

// Cache 用户档案 Redis 缓存。TTL<=0 表示缓存关闭（Get 恒未命中、Set 直接返回，
// 登录直读 MySQL）。
type Cache struct {
	comp   *uredis.URedisComponent
	prefix string        // 键前缀（{belong}/{serverType}:{zone}，跨实例共享同一档案缓存）
	ttl    time.Duration // 档案缓存 TTL
}

// NewCache 构造 Cache（组合根注入 uredis 组件与键前缀；测试注入任意前缀隔离）。
func NewCache(comp *uredis.URedisComponent, prefix string, ttl time.Duration) *Cache {
	return &Cache{comp: comp, prefix: prefix, ttl: ttl}
}

// userKey 档案缓存键：{prefix}:user:{userId}
func (c *Cache) userKey(userId string) string {
	return fmt.Sprintf("%s:user:%s", c.prefix, userId)
}

// GetUser 读档案缓存：命中返回 (data, true, nil)；未命中 (nil, false, nil)；
// 执行失败 (nil, false, err)——调用方降级直读 MySQL。
func (c *Cache) GetUser(ctx context.Context, userId string) ([]byte, bool, error) {
	if c.ttl <= 0 {
		return nil, false, nil
	}
	data, err := c.comp.GetClient(redisName).Get(ctx, c.userKey(userId)).Bytes()
	if err != nil {
		if uredis.IsNil(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

// SetUser 写档案缓存（TTL 自续）；缓存关闭时 no-op。
func (c *Cache) SetUser(ctx context.Context, userId string, data []byte) error {
	if c.ttl <= 0 {
		return nil
	}
	return c.comp.GetClient(redisName).Set(ctx, c.userKey(userId), data, c.ttl)
}
