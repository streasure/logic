package dmodel

import (
	"errors"
	"strings"
	"testing"

	"github.com/streasure/util/ugorm"
	"github.com/streasure/util/ugorm/dao"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// dryDB 无网络的 DryRun gorm（SkipInitializeWithVersion 跳版本探测、DisableAutomaticPing
// 免拨号、SkipDefaultTransaction——gorm 的 BeginTransaction 回调不判 DryRun 会直接 Begin 拨号）
func dryDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{
		DSN:                       "user:pass@tcp(127.0.0.1:1)/db",
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		DryRun:                 true,
		SkipDefaultTransaction: true,
		DisableAutomaticPing:   true,
		Logger:                 logger.Discard,
	})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}
	return db
}

// TestUserDaoTable 表名绑定与 sql/create_tables.sql 一致（防单例表名笔误）。
func TestUserDaoTable(t *testing.T) {
	if got := userDao.TableName(); got != UserTableName {
		t.Errorf("table = %q, want %q", got, UserTableName)
	}
	if UserTableName != "user_profile" {
		t.Errorf("UserTableName = %q, want user_profile", UserTableName)
	}
}

// TestUserDaoLoadSQL 按 user_id 查询拼装（经 dao.Query 生产同路径，DryRun 断言，
// 无需真库）。
func TestUserDaoLoadSQL(t *testing.T) {
	q, err := userDao.Query(t.Context(), dryDB(t), dao.Eq("user_id", "alice"))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	var row UserPO
	res := q.Take(&row)
	if res.Error != nil && !errors.Is(res.Error, gorm.ErrRecordNotFound) {
		t.Fatalf("Take: %v", res.Error)
	}
	sql := res.Statement.SQL.String()
	for _, want := range []string{"FROM `user_profile`", "WHERE user_id ="} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL 缺 %q: %s", want, sql)
		}
	}
}

// TestUserDaoInsertSQL 插入语句拼装（DryRun）。
func TestUserDaoInsertSQL(t *testing.T) {
	q, err := userDao.Query(t.Context(), dryDB(t))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	res := q.Create(&UserPO{UserId: "alice", NickName: "alice"})
	if res.Error != nil {
		t.Fatalf("Create: %v", res.Error)
	}
	sql := res.Statement.SQL.String()
	for _, want := range []string{"INSERT INTO `user_profile`", "user_id"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL 缺 %q: %s", want, sql)
		}
	}
}

// TestUserDaoCountSQL 计数语句拼装（DryRun）。
func TestUserDaoCountSQL(t *testing.T) {
	q, err := userDao.Query(t.Context(), dryDB(t))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	var n int64
	res := q.Count(&n)
	if res.Error != nil {
		t.Fatalf("Count: %v", res.Error)
	}
	if sql := res.Statement.SQL.String(); !strings.Contains(sql, "count(*)") {
		t.Errorf("SQL = %s, want COUNT(*)", sql)
	}
}

// TestRepoWithoutComponent 组件未 Init：取库失败上抛错误（不 panic、不静默成功）。
func TestRepoWithoutComponent(t *testing.T) {
	repo := NewRepo(&ugorm.Component{})
	if _, err := repo.LoadUser(t.Context(), "alice"); err == nil {
		t.Error("未初始化组件 LoadUser 应返回错误")
	}
	if err := repo.InsertUser(t.Context(), &UserPO{UserId: "alice"}); err == nil {
		t.Error("未初始化组件 InsertUser 应返回错误")
	}
	if _, err := repo.CountUsers(t.Context()); err == nil {
		t.Error("未初始化组件 CountUsers 应返回错误")
	}
}
