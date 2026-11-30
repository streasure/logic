package dmodel

import (
	"context"
	"errors"
	"time"

	"github.com/streasure/util/ugorm/dao"
	"gorm.io/gorm"
)

// UserTableName 用户档案表名（sql/create_tables.sql）
const UserTableName = "user_profile"

// userDao 绑定用户档案表的泛型 DAO（BaseDao 零可变状态，包级单例可安全并发复用）
var userDao = dao.NewBaseDao[UserPO](UserTableName)

// UserPO 用户档案行（账号维度存储；会话身份 fullUUID 每次登录由网关注入，不入库）。
type UserPO struct {
	ID          uint64    `gorm:"column:id;primaryKey" json:"id"`
	UserId      string    `gorm:"column:user_id" json:"user_id"`
	NickName    string    `gorm:"column:nickname" json:"nickname"`
	CurAvatarID int32     `gorm:"column:cur_avatar_id" json:"cur_avatar_id"`
	Items       []byte    `gorm:"column:items" json:"items"` // 道具快照 JSON（map<itemId,count>，v1 为空）
	CreatedAt   time.Time `gorm:"column:created_at" json:"created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at" json:"updated_at"`
}

// LoadUser 按账号读档案；不存在返回 (nil, nil)（调用方据此走建号路径）。
func (r *Repo) LoadUser(ctx context.Context, userId string) (*UserPO, error) {
	db, err := r.getDB(ctx)
	if err != nil {
		return nil, err
	}
	po, err := userDao.LoadOne(ctx, db, dao.Eq("user_id", userId))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return po, nil
}

// InsertUser 插入档案；uk_user_id 冲突返回错误（并发首登竞态由调用方重读裁决）。
func (r *Repo) InsertUser(ctx context.Context, po *UserPO) error {
	db, err := r.getDB(ctx)
	if err != nil {
		return err
	}
	_, err = userDao.Insert(ctx, db, po)
	return err
}

// CountUsers 档案总数（登录日志观测；失败由调用方降级为 -1，不拦业务）。
func (r *Repo) CountUsers(ctx context.Context) (int64, error) {
	db, err := r.getDB(ctx)
	if err != nil {
		return 0, err
	}
	return userDao.Count(ctx, db)
}
