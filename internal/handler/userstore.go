package handler

import "context"

// Record 用户档案快照（登录建号产物 + LoginAck.user 数据源）。
// 账号维度存储：会话身份（fullUUID）每次登录由网关注入，不入档案。
// 创建后 Items 只读（v1 无道具写入方），跨 goroutine 共享读取安全。
type Record struct {
	NickName    string          // 昵称（v1 占位 = 账号，真实业务替换）
	CurAvatarID int32           // 当前头像（v1 未接头像系统 = 0）
	Items       map[int32]int64 // 道具（v1 未接道具系统 = nil）
}

// UserStore 档案存储（消费方定义接口，铁律②）：生产实现是 internal/store
// （MySQL 主存 + Redis 缓存，见 store 包），测试注入内存假件——handler 只依赖
// 本接口，不感知存储介质，存储实现可整体替换。
type UserStore interface {
	// GetOrCreate 取账号档案；不存在以默认档案建号（昵称=账号）。
	// created 标识本次是否新建；存储故障返回 error（登录回
	// LoginCodeStorageError，不建号、不改绑）。
	GetOrCreate(ctx context.Context, userId string) (rec Record, created bool, err error)
	// Count 当前档案总数（登录日志观测；失败由调用方降级 -1，不拦业务）。
	Count(ctx context.Context) (int64, error)
}
