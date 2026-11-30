// Package dmodel MySQL 数据访问层（gorm），表结构见 sql/create_tables.sql。
// 业务层经此读写用户档案，不直接接触 gorm；组合根经 NewRepo 显式注入
// *ugorm.Component（无包级全局态、无服务定位器取用）。
package dmodel

import (
	"context"

	"github.com/streasure/util/ugorm"
	"gorm.io/gorm"
)

// dbKey 业务库在 logicserver.yaml db.configs 下的键名
const dbKey = "logicdb"

// Repo 用户档案数据访问层实例：DB 句柄由构造注入的 ugorm 组件按名取用。
type Repo struct {
	db *ugorm.Component
}

// NewRepo 构造 Repo（组合根注入 gorm 组件；测试注入未 Init 的组件走失败路径）。
func NewRepo(db *ugorm.Component) *Repo {
	return &Repo{db: db}
}

// getDB 取业务库句柄（组件未 Init / 库名未配置时返回错误，不上抛 panic）。
func (r *Repo) getDB(ctx context.Context) (*gorm.DB, error) {
	return r.db.GetDbContext(ctx, dbKey)
}
