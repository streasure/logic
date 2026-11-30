package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/streasure/logic/internal/dmodel"
)

// fakeRepo 内存主存假件：行为与 *dmodel.Repo 同语义（不存在回 nil,nil）。
type fakeRepo struct {
	users       map[string]*dmodel.UserPO
	loadErr     error
	insertErr   error
	countErr    error
	loadCalls   int
	insertCalls int
}

func newFakeRepo() *fakeRepo { return &fakeRepo{users: make(map[string]*dmodel.UserPO)} }

func (f *fakeRepo) LoadUser(_ context.Context, userId string) (*dmodel.UserPO, error) {
	f.loadCalls++
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return f.users[userId], nil
}

func (f *fakeRepo) InsertUser(_ context.Context, po *dmodel.UserPO) error {
	f.insertCalls++
	if f.insertErr != nil {
		return f.insertErr
	}
	f.users[po.UserId] = po
	return nil
}

func (f *fakeRepo) CountUsers(_ context.Context) (int64, error) {
	if f.countErr != nil {
		return 0, f.countErr
	}
	return int64(len(f.users)), nil
}

// fakeCache 内存缓存假件：行为与 *rmodel.Cache 同语义（关闭时恒未命中）。
type fakeCache struct {
	data     map[string][]byte
	getErr   error
	setErr   error
	getCalls int
	setCalls int
}

func newFakeCache() *fakeCache { return &fakeCache{data: make(map[string][]byte)} }

func (f *fakeCache) GetUser(_ context.Context, userId string) ([]byte, bool, error) {
	f.getCalls++
	if f.getErr != nil {
		return nil, false, f.getErr
	}
	data, ok := f.data[userId]
	return data, ok, nil
}

func (f *fakeCache) SetUser(_ context.Context, userId string, data []byte) error {
	f.setCalls++
	if f.setErr != nil {
		return f.setErr
	}
	f.data[userId] = data
	return nil
}

// TestGetOrCreateCacheHit 缓存命中直接回：不触主存、created=false、快照来自缓存。
func TestGetOrCreateCacheHit(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	st := New(repo, cache)
	// 预置缓存（仅缓存有、主存无——验证确实没走主存）
	mustSetCache(t, cache, "alice", `{"user_id":"alice","nickname":"Cached","cur_avatar_id":9}`)

	rec, created, err := st.GetOrCreate(context.Background(), "alice")
	if err != nil {
		t.Fatalf("GetOrCreate: %v", err)
	}
	if created {
		t.Error("缓存命中不应建号")
	}
	if rec.NickName != "Cached" || rec.CurAvatarID != 9 {
		t.Errorf("rec = %+v, want nickname=Cached avatar=9", rec)
	}
	if repo.loadCalls != 0 {
		t.Errorf("缓存命中不应读主存, loadCalls=%d", repo.loadCalls)
	}
}

// TestGetOrCreateCacheMissLoadsWithBackfill 缓存未命中 → 读 MySQL → 回填缓存。
func TestGetOrCreateCacheMissLoadsWithBackfill(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	repo.users["bob"] = &dmodel.UserPO{UserId: "bob", NickName: "Bobby", CurAvatarID: 7}
	st := New(repo, cache)

	rec, created, err := st.GetOrCreate(context.Background(), "bob")
	if err != nil {
		t.Fatalf("GetOrCreate: %v", err)
	}
	if created {
		t.Error("档案已存在不应建号")
	}
	if rec.NickName != "Bobby" || rec.CurAvatarID != 7 {
		t.Errorf("rec = %+v, want nickname=Bobby avatar=7（快照回档案现值）", rec)
	}
	if cache.setCalls != 1 {
		t.Errorf("回填缓存次数 = %d, want 1", cache.setCalls)
	}
	if _, ok := cache.data["bob"]; !ok {
		t.Error("缓存应回填档案")
	}
}

// TestGetOrCreateCreates 首登建号：默认档案（昵称=账号）、created=true、写穿缓存。
func TestGetOrCreateCreates(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	st := New(repo, cache)

	rec, created, err := st.GetOrCreate(context.Background(), "alice")
	if err != nil {
		t.Fatalf("GetOrCreate: %v", err)
	}
	if !created {
		t.Error("档案不存在应建号")
	}
	if rec.NickName != "alice" {
		t.Errorf("nickname = %q, want alice（v1 占位：账号即昵称）", rec.NickName)
	}
	if repo.insertCalls != 1 {
		t.Errorf("insertCalls = %d, want 1", repo.insertCalls)
	}
	if _, ok := cache.data["alice"]; !ok {
		t.Error("建号后应写穿缓存")
	}
	// 二登复用
	_, created, err = st.GetOrCreate(context.Background(), "alice")
	if err != nil || created {
		t.Errorf("二登 created=%v err=%v, want false nil", created, err)
	}
}

// TestGetOrCreateRedisDegrade Redis 故障降级直读 MySQL：登录不受缓存故障影响。
func TestGetOrCreateRedisDegrade(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	repo.users["bob"] = &dmodel.UserPO{UserId: "bob", NickName: "Bobby"}
	cache.getErr = errors.New("redis down")
	st := New(repo, cache)

	rec, created, err := st.GetOrCreate(context.Background(), "bob")
	if err != nil {
		t.Fatalf("Redis 故障应降级直读 MySQL，err = %v", err)
	}
	if created || rec.NickName != "Bobby" {
		t.Errorf("created=%v rec=%+v, want false + 档案现值", created, rec)
	}
}

// TestGetOrCreateCacheCorrupt 缓存内容损坏：丢弃重读 MySQL（不回坏快照）。
func TestGetOrCreateCacheCorrupt(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	repo.users["bob"] = &dmodel.UserPO{UserId: "bob", NickName: "Bobby"}
	cache.data["bob"] = []byte("{not json")
	st := New(repo, cache)

	rec, created, err := st.GetOrCreate(context.Background(), "bob")
	if err != nil || created {
		t.Fatalf("created=%v err=%v, want false nil", created, err)
	}
	if rec.NickName != "Bobby" {
		t.Errorf("nickname = %q, want Bobby（损坏缓存不回坏快照）", rec.NickName)
	}
}

// TestGetOrCreateInsertRace 并发首登竞态：插入冲突 → 重读落库者，created=false。
func TestGetOrCreateInsertRace(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	repo.insertErr = errors.New("Duplicate entry 'alice' for key 'uk_user_id'")
	repo.users["alice"] = &dmodel.UserPO{UserId: "alice", NickName: "alice"}
	st := New(repo, cache)

	rec, created, err := st.GetOrCreate(context.Background(), "alice")
	if err != nil {
		t.Fatalf("竞态落败方应以落库者为准, err = %v", err)
	}
	if created {
		t.Error("竞态落败方 created 应为 false（另一路已建号）")
	}
	if rec.NickName != "alice" {
		t.Errorf("nickname = %q, want alice", rec.NickName)
	}
}

// TestGetOrCreateDBLoadError MySQL 读故障：错误上抛（登录回 500），不建号。
func TestGetOrCreateDBLoadError(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	repo.loadErr = errors.New("mysql down")
	st := New(repo, cache)

	_, _, err := st.GetOrCreate(context.Background(), "alice")
	if err == nil {
		t.Fatal("主存故障应上抛错误")
	}
	if repo.insertCalls != 0 {
		t.Error("读失败不应继续建号")
	}
}

// TestGetOrCreateInsertErrorNoRecord 插入失败且重读仍无档案：错误上抛（真故障，
// 非竞态）。
func TestGetOrCreateInsertErrorNoRecord(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	repo.insertErr = errors.New("mysql write error")
	st := New(repo, cache)

	_, _, err := st.GetOrCreate(context.Background(), "alice")
	if err == nil {
		t.Fatal("插入失败且无落库者应上抛错误")
	}
	if !strings.Contains(err.Error(), "create user alice") {
		t.Errorf("err = %v, want 包含 create user alice", err)
	}
}

// TestGetOrCreateItemsRoundtrip 道具快照解包：PO.items JSON → Record.Items。
func TestGetOrCreateItemsRoundtrip(t *testing.T) {
	repo, cache := newFakeRepo(), newFakeCache()
	repo.users["eve"] = &dmodel.UserPO{UserId: "eve", NickName: "Eve", Items: []byte(`{"1001":3}`)}
	st := New(repo, cache)

	rec, _, err := st.GetOrCreate(context.Background(), "eve")
	if err != nil {
		t.Fatalf("GetOrCreate: %v", err)
	}
	if rec.Items[1001] != 3 {
		t.Errorf("items[1001] = %d, want 3（%v）", rec.Items[1001], rec.Items)
	}
}

// TestGetOrCreateNilCache 无缓存（nil）：直读主存，不 panic。
func TestGetOrCreateNilCache(t *testing.T) {
	repo := newFakeRepo()
	st := New(repo, nil)

	_, created, err := st.GetOrCreate(context.Background(), "alice")
	if err != nil || !created {
		t.Fatalf("created=%v err=%v, want true nil", created, err)
	}
}

// TestCount 透传主存计数（登录日志观测）。
func TestCount(t *testing.T) {
	repo := newFakeRepo()
	repo.users["a"] = &dmodel.UserPO{UserId: "a"}
	repo.users["b"] = &dmodel.UserPO{UserId: "b"}
	st := New(repo, newFakeCache())

	n, err := st.Count(context.Background())
	if err != nil || n != 2 {
		t.Errorf("Count = %d, %v, want 2 nil", n, err)
	}

	repo.countErr = errors.New("mysql down")
	if _, err := st.Count(context.Background()); err == nil {
		t.Error("计数故障应上抛（调用方降级 -1）")
	}
}

// mustSetCache 往假缓存写入一条档案 JSON。
func mustSetCache(t *testing.T, cache *fakeCache, userId, data string) {
	t.Helper()
	if err := cache.SetUser(context.Background(), userId, []byte(data)); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	cache.setCalls = 0 // 种子不计数
}
