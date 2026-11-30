package handler

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/streasure/logic/internal/config"

	logic "github.com/streasure/logic"
	protocol "github.com/streasure/protocol/gateway"
	logicpb "github.com/streasure/protocol/logic"
	"google.golang.org/protobuf/proto"
)

// memStore handler.UserStore 的内存测试假件：无网络，语义与生产实现
// （internal/store）同构——不存在即建号（昵称=账号）。
type memStore struct {
	mu    sync.Mutex
	users map[string]Record
}

func newMemStore() *memStore { return &memStore{users: make(map[string]Record)} }

func (s *memStore) GetOrCreate(_ context.Context, userId string) (Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.users[userId]; ok {
		return rec, false, nil
	}
	rec := Record{NickName: userId}
	s.users[userId] = rec
	return rec, true, nil
}

func (s *memStore) Count(_ context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int64(len(s.users)), nil
}

// seed 预置档案（二登取档用例模拟已有账号）。
func (s *memStore) seed(userId string, rec Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[userId] = rec
}

// count 当前账号数（断言用）。
func (s *memStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.users)
}

// errStore 存储故障假件（GetOrCreate 恒失败，验证 500 拒绝语义）。
type errStore struct{}

func (s *errStore) GetOrCreate(context.Context, string) (Record, bool, error) {
	return Record{}, false, errors.New("storage unavailable")
}

func (s *errStore) Count(context.Context) (int64, error) { return 0, nil }

// newTestHandler 构造未 Start 的服务 + handler（无网络、无注册，纯内存）。
func newTestHandler(t *testing.T) (*Handlers, *logic.Service) {
	t.Helper()
	svc := logic.NewService(logic.WithServiceID("handler-test"))
	return New(svc, &config.Config{ServerID: "handler-test"}, newMemStore()), svc
}

// loginMsg 组装一条 LoginGate 上游消息（与网关转发形态一致）。
func loginMsg(sessionID string) *protocol.StreamData {
	body, err := proto.Marshal(&protocol.LoginGateReq{ServerId: "handler-test", UserId: "u1"})
	if err != nil {
		panic(err)
	}
	return &protocol.StreamData{Cmd: protocol.CmdLoginGate, SessionId: sessionID, UserKey: "u1", Data: body}
}

// logicLoginMsg 组装一条 CmdLogicLoginReq 上游消息（与网关转发形态一致：
// UserKey 是网关注入的 fullUUID `{serverId}:{userId}`）。
func logicLoginMsg(sessionID, userUUID string) *protocol.StreamData {
	return logicLoginMsgOf(sessionID, userUUID, "u1")
}

// logicLoginMsgOf 同上，账号可指定（建号/快照用例覆盖多账号）。
func logicLoginMsgOf(sessionID, userUUID, userId string) *protocol.StreamData {
	body, err := proto.Marshal(&logicpb.LoginReq{UserId: userId, LoginKey: "k1", IsReconnect: true})
	if err != nil {
		panic(err)
	}
	return &protocol.StreamData{Cmd: protocol.CmdLogicLoginReq, SessionId: sessionID, UserKey: userUUID, Data: body}
}

// dispatch 经 SDK 公开分发入口同步执行（respCmd=0 → 无应答）。
func dispatch(t *testing.T, svc *logic.Service, msg *protocol.StreamData) {
	t.Helper()
	if _, err := svc.Server().SendMessage(context.Background(), msg); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
}

// TestLoginGateJoinGroup 正常路径：入组、计数归零、未丢弃。
func TestLoginGateJoinGroup(t *testing.T) {
	h, svc := newTestHandler(t)
	dispatch(t, svc, loginMsg("sess-1"))

	if got := svc.Server().GetGroupCount(defaultGroup); got != 1 {
		t.Fatalf("group members = %d, want 1", got)
	}
	if got := h.InFlight(); got != 0 {
		t.Errorf("InFlight() = %d, want 0", got)
	}
	if got := h.Dropped(); got != 0 {
		t.Errorf("Dropped() = %d, want 0", got)
	}
	if h.Draining() {
		t.Error("Draining() = true before BeginDrain")
	}
}

// TestDrainDropsNewRequests drain 后到达的请求：不入组、dropped++、在途归零。
func TestDrainDropsNewRequests(t *testing.T) {
	h, svc := newTestHandler(t)
	h.BeginDrain()

	dispatch(t, svc, loginMsg("sess-2"))

	if got := svc.Server().GetGroupCount(defaultGroup); got != 0 {
		t.Fatalf("draining 期间入组成员 = %d, want 0", got)
	}
	if got := h.Dropped(); got != 1 {
		t.Errorf("Dropped() = %d, want 1", got)
	}
	if got := h.InFlight(); got != 0 {
		t.Errorf("InFlight() = %d, want 0", got)
	}
}

// TestLogicLoginAckKeepsGatewayUserKey 登录应答的 user_key 必须回显网关注入的
// fullUUID（`{serverId}:{userId}`），不能回裸 userId。
// 依据：SDK 应答分发见应答 user_key 非空即覆盖响应 StreamData.UserKey，
// 网关收到后执行 UpdateConnectionUserUUID 改绑连接身份——回裸键会让
// 按 fullUUID 查重的重复登录踢旧连接失效（login.go GetUserConnection），
// 且跨逻辑分片同 userId 的会话索引互撞。
func TestLogicLoginAckKeepsGatewayUserKey(t *testing.T) {
	_, svc := newTestHandler(t)
	const fullUUID = "handler-test:u1"

	resp, err := svc.Server().SendMessage(context.Background(), logicLoginMsg("sess-ll-1", fullUUID))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if resp == nil {
		t.Fatal("resp = nil, want LoginAck 应答")
	}
	if resp.Cmd != protocol.CmdLogicLoginAck {
		t.Errorf("resp.Cmd = %d, want %d", resp.Cmd, protocol.CmdLogicLoginAck)
	}
	if resp.UserKey != fullUUID {
		t.Errorf("应答 UserKey = %q, want fullUUID %q（裸 userId 会触发网关身份改绑）", resp.UserKey, fullUUID)
	}
	ack := new(logicpb.LoginAck)
	if err := proto.Unmarshal(resp.Data, ack); err != nil {
		t.Fatalf("unmarshal LoginAck: %v", err)
	}
	if ack.UserKey != fullUUID {
		t.Errorf("LoginAck.user_key = %q, want %q", ack.UserKey, fullUUID)
	}
	if ack.ServerTime == 0 {
		t.Error("LoginAck.serverTime = 0, want 非 0")
	}
}

// mustLoginAck 断言应答形态并解出 LoginAck（新登录用例共用）。
func mustLoginAck(t *testing.T, resp *protocol.StreamData, fullUUID string) *logicpb.LoginAck {
	t.Helper()
	if resp == nil {
		t.Fatal("resp = nil, want LoginAck 应答")
	}
	if resp.Cmd != protocol.CmdLogicLoginAck {
		t.Fatalf("resp.Cmd = %d, want %d", resp.Cmd, protocol.CmdLogicLoginAck)
	}
	if resp.UserKey != fullUUID {
		t.Fatalf("应答 UserKey = %q, want fullUUID %q", resp.UserKey, fullUUID)
	}
	ack := new(logicpb.LoginAck)
	if err := proto.Unmarshal(resp.Data, ack); err != nil {
		t.Fatalf("unmarshal LoginAck: %v", err)
	}
	return ack
}

// TestLogicLoginCreatesAccount 首登建号：内存档案不存在即建默认档案，
// LoginAck.user 回快照（昵称=账号），账号仓 +1。
func TestLogicLoginCreatesAccount(t *testing.T) {
	h, svc := newTestHandler(t)
	const fullUUID = "handler-test:alice"

	resp, err := svc.Server().SendMessage(context.Background(), logicLoginMsgOf("sess-mk-1", fullUUID, "alice"))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	ack := mustLoginAck(t, resp, fullUUID)

	if ack.GetCode() != logicpb.LoginCodeOK {
		t.Errorf("LoginAck.code = %d, want %d（成功零值）", ack.GetCode(), logicpb.LoginCodeOK)
	}
	if ack.GetUser() == nil {
		t.Fatal("LoginAck.user = nil, want 建号快照")
	}
	if got := ack.GetUser().GetNickName(); got != "alice" {
		t.Errorf("nickName = %q, want %q（v1 占位：账号即昵称）", got, "alice")
	}
	if got := ack.GetUser().GetUuid(); got != fullUUID {
		t.Errorf("UserInfo.uuid = %q, want 会话身份 %q", got, fullUUID)
	}
	if got := h.store.(*memStore).count(); got != 1 {
		t.Errorf("accounts = %d, want 1", got)
	}
}

// TestLogicLoginReusesAccountSnapshot 二登取档：档案已存在不重建，
// 快照回档案现值（而非建号默认值）。
func TestLogicLoginReusesAccountSnapshot(t *testing.T) {
	h, svc := newTestHandler(t)
	const fullUUID = "handler-test:bob"
	// 预置档案（模拟已有账号 + 已改昵称/头像）。
	h.store.(*memStore).seed("bob", Record{NickName: "Bobby", CurAvatarID: 7})

	resp, err := svc.Server().SendMessage(context.Background(), logicLoginMsgOf("sess-mk-2", fullUUID, "bob"))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	ack := mustLoginAck(t, resp, fullUUID)

	if got := ack.GetUser().GetNickName(); got != "Bobby" {
		t.Errorf("nickName = %q, want 档案现值 %q（二登不重建）", got, "Bobby")
	}
	if got := ack.GetUser().GetCurAvatarId(); got != 7 {
		t.Errorf("curAvatarId = %d, want 7", got)
	}
	if got := h.store.(*memStore).count(); got != 1 {
		t.Errorf("accounts = %d, want 1（不重复建号）", got)
	}
}

// TestLogicLoginRejectsMissingUserId 缺 userId：回 LoginAck{code=400} 失败
// 应答（user/user_key 置空、不建号），不再沉默不回包。
func TestLogicLoginRejectsMissingUserId(t *testing.T) {
	h, svc := newTestHandler(t)

	resp, err := svc.Server().SendMessage(context.Background(), logicLoginMsgOf("sess-mk-3", "handler-test:", ""))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	// 响应 StreamData.UserKey 仍回填请求侧注入值（SDK 兜底，等值无实际改绑），
	// 但应答体 LoginAck.user_key 置空、不携带改绑键。
	ack := mustLoginAck(t, resp, "handler-test:")
	if ack.GetUserKey() != "" {
		t.Errorf("LoginAck.user_key = %q, want 空（失败不回显改绑键）", ack.GetUserKey())
	}
	if ack.GetCode() != logicpb.LoginCodeMissingUserID {
		t.Errorf("LoginAck.code = %d, want %d", ack.GetCode(), logicpb.LoginCodeMissingUserID)
	}
	if ack.GetMessage() == "" {
		t.Error("LoginAck.message 为空，失败应说明原因")
	}
	if ack.GetUser() != nil {
		t.Errorf("LoginAck.user = %+v, want nil（失败不回快照）", ack.GetUser())
	}
	if got := h.store.(*memStore).count(); got != 0 {
		t.Errorf("accounts = %d, want 0（缺 userId 不建号）", got)
	}
}

// TestLogicLoginStorageErrorRejects500 存储故障（MySQL 不可用等）：回
// LoginAck{code=500} 服务端失败应答（user/user_key 置空、不建号、不改绑），
// 客户端可与 400 客户端错误区分。
func TestLogicLoginStorageErrorRejects500(t *testing.T) {
	svc := logic.NewService(logic.WithServiceID("handler-test"))
	_ = New(svc, &config.Config{ServerID: "handler-test"}, &errStore{})

	resp, err := svc.Server().SendMessage(context.Background(),
		logicLoginMsgOf("sess-store-err", "handler-test:dave", "dave"))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	ack := mustLoginAck(t, resp, "handler-test:dave")
	if ack.GetCode() != logicpb.LoginCodeStorageError {
		t.Errorf("LoginAck.code = %d, want %d（存储故障）", ack.GetCode(), logicpb.LoginCodeStorageError)
	}
	if ack.GetMessage() == "" {
		t.Error("LoginAck.message 为空，失败应说明原因")
	}
	if ack.GetUser() != nil || ack.GetUserKey() != "" {
		t.Errorf("存储故障不建号不改绑：user=%v user_key=%q", ack.GetUser(), ack.GetUserKey())
	}
}

// TestWrapInFlightAccounting wrap 的在途计数：handler 执行期间为 1，返回后归零。
func TestWrapInFlightAccounting(t *testing.T) {
	h, _ := newTestHandler(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	wrapped := h.wrap(func(ctx *logic.Context, req proto.Message) proto.Message {
		close(entered)
		<-release
		return nil
	})

	done := make(chan struct{})
	go func() {
		wrapped(&logic.Context{}, &protocol.LoginGateReq{})
		close(done)
	}()
	<-entered
	if got := h.InFlight(); got != 1 {
		t.Fatalf("InFlight() = %d during handler, want 1", got)
	}
	close(release)
	<-done
	if got := h.InFlight(); got != 0 {
		t.Fatalf("InFlight() = %d after handler, want 0", got)
	}
}

// TestDrainKeepsInFlight 时序关键路径：请求已过 drain 门后才 BeginDrain，
// 业务照常完成（drain 只拒新、不杀在途），且在途归零发生在业务结束后。
func TestDrainKeepsInFlight(t *testing.T) {
	h, _ := newTestHandler(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	ran := make(chan struct{})
	wrapped := h.wrap(func(ctx *logic.Context, req proto.Message) proto.Message {
		close(entered)
		<-release
		close(ran)
		return nil
	})

	done := make(chan struct{})
	go func() {
		wrapped(&logic.Context{}, &protocol.LoginGateReq{})
		close(done)
	}()
	<-entered
	h.BeginDrain() // 在途请求已过门：不应被拒绝
	close(release)
	<-done

	select {
	case <-ran:
	default:
		t.Fatal("BeginDrain 中断了在途业务（drain 只应拒新）")
	}
	if got := h.InFlight(); got != 0 {
		t.Errorf("InFlight() = %d, want 0", got)
	}
	if got := h.Dropped(); got != 0 {
		t.Errorf("Dropped() = %d, want 0（在途请求不计 dropped）", got)
	}
}
