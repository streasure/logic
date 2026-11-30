// Package store 用户档案存储编排：MySQL 主存（dmodel）+ Redis 缓存（rmodel），
// 实现 handler.UserStore（消费方定义接口）。
//
// 读写语义（cache-aside / 写穿）：
//   - 读：缓存命中直接回；未命中读 MySQL 回填；Redis 故障降级直读 MySQL（告警不拦登录）；
//   - 建号：MySQL 插入成功后写缓存；并发首登竞态以落库者为准（插入冲突重读）；
//   - 写缓存失败仅告警——MySQL 是唯一真相，缓存只是加速层；
//   - MySQL 故障上抛，登录回 LoginCodeStorageError（500），不建号、不改绑。
package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/streasure/logic/internal/dmodel"
	"github.com/streasure/logic/internal/handler"
	"github.com/streasure/util/tlog"
)

// userRepo 档案主存（*dmodel.Repo 实现；测试注入内存假件）
type userRepo interface {
	LoadUser(ctx context.Context, userId string) (*dmodel.UserPO, error)
	InsertUser(ctx context.Context, po *dmodel.UserPO) error
	CountUsers(ctx context.Context) (int64, error)
}

// userCache 档案缓存（*rmodel.Cache 实现；测试注入假件）
type userCache interface {
	GetUser(ctx context.Context, userId string) ([]byte, bool, error)
	SetUser(ctx context.Context, userId string, data []byte) error
}

// Store 用户档案存储（handler.UserStore 生产实现）。
type Store struct {
	repo  userRepo
	cache userCache
}

// 编译期断言：Store 必须满足消费方定义的存储接口。
var _ handler.UserStore = (*Store)(nil)

// New 构造 Store（组合根注入主存与缓存；nil cache = 无缓存直读主存）。
func New(repo userRepo, cache userCache) *Store {
	return &Store{repo: repo, cache: cache}
}

// GetOrCreate 取档案；不存在以默认档案建号（昵称=账号）。
func (s *Store) GetOrCreate(ctx context.Context, userId string) (handler.Record, bool, error) {
	// 1) 缓存读穿：命中直接回（Redis 故障降级直读 MySQL，不拦登录）
	if rec, hit := s.cacheGet(ctx, userId); hit {
		return rec, false, nil
	}

	// 2) MySQL 主存
	po, err := s.repo.LoadUser(ctx, userId)
	if err != nil {
		return handler.Record{}, false, fmt.Errorf("load user %s: %w", userId, err)
	}
	if po != nil {
		s.cacheSet(ctx, userId, po)
		return toRecord(po), false, nil
	}

	// 3) 首登建号：默认档案（昵称=账号）
	po = &dmodel.UserPO{UserId: userId, NickName: userId}
	if err := s.repo.InsertUser(ctx, po); err != nil {
		// 并发首登竞态：另一路已插入成功，以落库者为准（created=false）
		existing, lerr := s.repo.LoadUser(ctx, userId)
		if lerr != nil || existing == nil {
			return handler.Record{}, false, fmt.Errorf("create user %s: %w", userId, err)
		}
		s.cacheSet(ctx, userId, existing)
		return toRecord(existing), false, nil
	}
	s.cacheSet(ctx, userId, po)
	return toRecord(po), true, nil
}

// Count 档案总数（透传主存）。
func (s *Store) Count(ctx context.Context) (int64, error) {
	return s.repo.CountUsers(ctx)
}

// cacheGet 读缓存并反序列化；未命中/缓存关闭/故障/内容损坏一律 (零值, false)，
// 故障与损坏降级走 MySQL（告警保留现场）。
func (s *Store) cacheGet(ctx context.Context, userId string) (handler.Record, bool) {
	if s.cache == nil {
		return handler.Record{}, false
	}
	data, hit, err := s.cache.GetUser(ctx, userId)
	if err != nil {
		tlog.Warn(ctx, "user cache get failed, fallback to mysql user=%s error=%v", userId, err)
		return handler.Record{}, false
	}
	if !hit {
		return handler.Record{}, false
	}
	var po dmodel.UserPO
	if err := json.Unmarshal(data, &po); err != nil {
		tlog.Warn(ctx, "user cache corrupt, reload from mysql user=%s error=%v", userId, err)
		return handler.Record{}, false
	}
	return toRecord(&po), true
}

// cacheSet 写缓存（失败仅告警：主存已是真相，缓存是加速层）。
func (s *Store) cacheSet(ctx context.Context, userId string, po *dmodel.UserPO) {
	if s.cache == nil {
		return
	}
	data, err := json.Marshal(po)
	if err != nil {
		tlog.Warn(ctx, "user cache marshal failed user=%s error=%v", userId, err)
		return
	}
	if err := s.cache.SetUser(ctx, userId, data); err != nil {
		tlog.Warn(ctx, "user cache set failed user=%s error=%v", userId, err)
	}
}

// toRecord PO → handler.Record 快照（items JSON 解包；nil/损坏 = v1 无道具）。
func toRecord(po *dmodel.UserPO) handler.Record {
	rec := handler.Record{NickName: po.NickName, CurAvatarID: po.CurAvatarID}
	if len(po.Items) > 0 {
		if err := json.Unmarshal(po.Items, &rec.Items); err != nil {
			tlog.Warn(context.TODO(), "user items corrupt, snapshot without items user=%s error=%v",
				po.UserId, err)
		}
	}
	return rec
}
