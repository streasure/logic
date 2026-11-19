package handler

import "sync"

// userRecord 内存用户档案（登录建号产物 + 快照来源）。
// 首版无持久化（sgate 设计案 §5.5：存储层按需再建）：进程内存保存、重启即失；
// 接入真实存储（dmodel/rmodel）时由存储实现整体替换，handler 不感知。
// 创建后 items 只读（v1 无道具写入方），跨 goroutine 共享读取安全。
type userRecord struct {
	nickName    string          // 昵称（v1 占位 = 账号，真实业务替换）
	curAvatarID int32           // 当前头像（v1 未接头像系统 = 0）
	items       map[int32]int64 // 道具（v1 未接道具系统 = nil）
}

// userStore 账号（userId）→ 档案 的进程内仓库。
// 铁律：不做包级变量（无运行时可变包状态），由 Handlers 持有、经组合根间接持有。
// 无淘汰、无容量上限——首版从简；登录频次低（每会话一次），写锁足够。
type userStore struct {
	mu    sync.Mutex
	users map[string]*userRecord
}

func newUserStore() *userStore {
	return &userStore{users: make(map[string]*userRecord)}
}

// getOrCreate 取账号档案；不存在则以默认值建号。返回档案值拷贝
// （items 为只读共享引用，创建后不变）。并发首登同账号只建一次。
// 会话身份（fullUUID）不入档案：按账号维度存业务数据，会话身份每次
// 登录由网关注入（ctx.UserUUID），随应答回传。
func (s *userStore) getOrCreate(userId string) (userRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.users[userId]; ok {
		return *rec, false
	}
	rec := &userRecord{
		nickName: userId, // v1 占位：账号即昵称
	}
	s.users[userId] = rec
	return *rec, true
}

// count 当前内存账号数（登录日志观测；无淘汰下用于发现内存增长）。
func (s *userStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.users)
}
