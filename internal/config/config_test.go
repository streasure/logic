package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// headYAML 最小合法头部（满足必填项；存储段由用例组合，缺省走 default）
const headYAML = `
belong: "default"
zone: "default"
serverId: "t1"
ports:
  grpcPort: 50053
etcd:
  endpoints: ["http://127.0.0.1:2379"]
`

// redisYAML 默认 redis 段（实例 + 读写超时；连接池参数未配置 → 0/空 = uredis 默认）
const redisYAML = `
redis:
  readTimeout: 3s
  writeTimeout: 3s
  instances:
    rdb:
      network: tcp
      address: "127.0.0.1:6379"
      db: 2
`

// dbYAML 默认 db 段（业务库连接信息 + 池参数）
const dbYAML = `
db:
  configs:
    logicdb:
      dbname: "logicdb"
      host: "127.0.0.1"
      port: 3306
      uid: "root"
      pwd: "root"
  maxIdleConns: 10
  maxOpenConns: 50
`

// baseYAML 最小合法配置（头部 + 存储两段；其余字段走 default 标签）
const baseYAML = headYAML + redisYAML + dbYAML

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "logicserver.yaml")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return p
}

// TestLoadDefaults 新增字段的默认值：观测端点仅本机回环、drain 10s。
func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(writeTemp(t, baseYAML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Ports.MetricsAddr != "127.0.0.1:6061" {
		t.Errorf("metricsAddr = %q, want 127.0.0.1:6061", cfg.Ports.MetricsAddr)
	}
	if cfg.DrainGrace != 10*time.Second {
		t.Errorf("drainGrace = %s, want 10s", cfg.DrainGrace)
	}
}

// TestLoadExplicitZeroDrainGrace 显式 0 保留（= 停机不等待），不被 default 覆盖。
func TestLoadExplicitZeroDrainGrace(t *testing.T) {
	cfg, err := Load(writeTemp(t, baseYAML+"drainGrace: 0s\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DrainGrace != 0 {
		t.Errorf("drainGrace = %s, want 0（显式 0 应保留）", cfg.DrainGrace)
	}
}

// TestLoadInvalidMetricsAddr 端点格式与端口范围校验失败即失败启动。
func TestLoadInvalidMetricsAddr(t *testing.T) {
	cases := []struct {
		name string
		addr string
	}{
		{"非 host:port", "nope"},
		{"端口超界", "127.0.0.1:70000"},
		{"端口非数字", "127.0.0.1:http"},
		{"显式空串", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			yaml := strings.Replace(baseYAML, "  grpcPort: 50053",
				"  grpcPort: 50053\n  metricsAddr: \""+tc.addr+"\"", 1)
			_, err := Load(writeTemp(t, yaml))
			if err == nil {
				t.Fatalf("metricsAddr %q 应校验失败", tc.addr)
			}
		})
	}
}

// TestLoadNegativeDrainGrace 负值非法（0 才是"不等待"）。
func TestLoadNegativeDrainGrace(t *testing.T) {
	_, err := Load(writeTemp(t, baseYAML+"drainGrace: -1s\n"))
	if err == nil {
		t.Fatal("drainGrace: -1s 应校验失败")
	}
}

// TestLoadGRPCWindowSize 窗口配置：默认 0（= SDK 默认 524288）、显式值保留、负值非法。
func TestLoadGRPCWindowSize(t *testing.T) {
	t.Run("默认 0", func(t *testing.T) {
		cfg, err := Load(writeTemp(t, baseYAML))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.GRPCWindowSize != 0 {
			t.Errorf("grpcWindowSize = %d, want 0（0 = SDK 默认）", cfg.GRPCWindowSize)
		}
	})
	t.Run("显式值保留", func(t *testing.T) {
		cfg, err := Load(writeTemp(t, baseYAML+"grpcWindowSize: 1048576\n"))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.GRPCWindowSize != 1048576 {
			t.Errorf("grpcWindowSize = %d, want 1048576", cfg.GRPCWindowSize)
		}
	})
	t.Run("负值非法", func(t *testing.T) {
		if _, err := Load(writeTemp(t, baseYAML+"grpcWindowSize: -1\n")); err == nil {
			t.Fatal("grpcWindowSize: -1 应校验失败")
		}
	})
}

// TestLoadPprofDefault 开关默认关（不开天窗），显式 true 保留。
func TestLoadPprofDefault(t *testing.T) {
	cfg, err := Load(writeTemp(t, baseYAML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Pprof {
		t.Error("pprof 默认应为 false")
	}
	cfg, err = Load(writeTemp(t, baseYAML+"pprof: true\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Pprof {
		t.Error("pprof: true 应保留")
	}
}

// TestLoadStorageCacheTtl 档案缓存 TTL：默认 30m、显式 0 保留（= 关闭缓存）、负值非法。
func TestLoadStorageCacheTtl(t *testing.T) {
	t.Run("默认 30m", func(t *testing.T) {
		cfg, err := Load(writeTemp(t, baseYAML))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Storage.CacheTtl != 30*time.Minute {
			t.Errorf("storage.cacheTtl = %s, want 30m", cfg.Storage.CacheTtl)
		}
	})
	t.Run("显式 0 保留", func(t *testing.T) {
		cfg, err := Load(writeTemp(t, baseYAML+"storage:\n  cacheTtl: 0s\n"))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Storage.CacheTtl != 0 {
			t.Errorf("storage.cacheTtl = %s, want 0（显式 0 = 关闭缓存）", cfg.Storage.CacheTtl)
		}
	})
	t.Run("负值非法", func(t *testing.T) {
		if _, err := Load(writeTemp(t, baseYAML+"storage:\n  cacheTtl: -1s\n")); err == nil {
			t.Fatal("storage.cacheTtl: -1s 应校验失败")
		}
	})
}

// TestLoadRedisDbExplicit 显式存储段应原样解析（redis 实例连接信息 + 业务库连接项）。
func TestLoadRedisDbExplicit(t *testing.T) {
	cfg, err := Load(writeTemp(t, baseYAML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	inst, ok := cfg.Redis.Instances["rdb"]
	if !ok {
		t.Fatal("redis.instances[rdb] 缺失")
	}
	if inst.Address != "127.0.0.1:6379" || inst.DB != 2 {
		t.Errorf("redis.instances[rdb] = %+v, want address=127.0.0.1:6379 db=2", inst)
	}
	if cfg.Redis.ReadTimeout != "3s" {
		t.Errorf("redis.readTimeout = %q, want 3s", cfg.Redis.ReadTimeout)
	}
	entry, ok := cfg.Db.Configs["logicdb"]
	if !ok {
		t.Fatal("db.configs[logicdb] 缺失")
	}
	if entry.DbName != "logicdb" || entry.Host != "127.0.0.1" || entry.Port != 3306 {
		t.Errorf("db.configs[logicdb] = %+v, want dbname/logicdb host/127.0.0.1 port/3306", entry)
	}
	if cfg.Db.MaxOpenConns != 50 {
		t.Errorf("db.maxOpenConns = %d, want 50", cfg.Db.MaxOpenConns)
	}
}

// TestLoadMissingStorage 存储段必填：缺 redis / 缺 db 均在加载期失败（全部接入，
// 不留到运行期首个登录）。
func TestLoadMissingStorage(t *testing.T) {
	t.Run("缺 redis", func(t *testing.T) {
		if _, err := Load(writeTemp(t, headYAML+dbYAML)); err == nil {
			t.Fatal("缺 redis 段应校验失败")
		}
	})
	t.Run("缺 db", func(t *testing.T) {
		if _, err := Load(writeTemp(t, headYAML+redisYAML)); err == nil {
			t.Fatal("缺 db 段应校验失败")
		}
	})
	t.Run("redis 无实例", func(t *testing.T) {
		if _, err := Load(writeTemp(t, headYAML+"redis:\n  readTimeout: 3s\n"+dbYAML)); err == nil {
			t.Fatal("redis.instances 为空应校验失败")
		}
	})
}
