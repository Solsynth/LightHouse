package accountevents

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
	"src.solsynth.dev/sosys/stargate/model"
)

type fakePersonalityServer struct {
	gen.UnimplementedDyPersonalityServiceServer
	mu      sync.Mutex
	lastReq *gen.DyCompletePersonalityRequest
	lastMD  metadata.MD
	reply   string
	err     error
}

func (f *fakePersonalityServer) Complete(ctx context.Context, req *gen.DyCompletePersonalityRequest) (*gen.DyCompletePersonalityResponse, error) {
	f.mu.Lock()
	f.lastReq = req
	f.lastMD, _ = metadata.FromIncomingContext(ctx)
	reply, err := f.reply, f.err
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &gen.DyCompletePersonalityResponse{Content: reply}, nil
}

func startFakePersonality(t *testing.T, srv *fakePersonalityServer) gen.DyPersonalityServiceClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	gen.RegisterDyPersonalityServiceServer(grpcServer, srv)
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(func() {
		grpcServer.Stop()
		_ = listener.Close()
	})

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial fake personality: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return gen.NewDyPersonalityServiceClient(conn)
}

func TestPersonaFortuneGeneratorParsesFencedJSONAndContext(t *testing.T) {
	srv := &fakePersonalityServer{
		reply: "```json\n" + `{
			"poem": "周五早起抽到凶，正好名正言顺降低期待。",
			"summary": "周五清晨略逆风，收尾一件旧事就够本。",
			"summary_detail": "七点多就来摇签，今天把最烦的收尾活切小做完，下午就轻松了。",
			"lucky_action": "清掉一半攒了一周的浏览器标签页。",
			"avoid_action": "周五下午五点临时重构旧模块。",
			"ritual": "放一首喜欢的歌当开场 BGM。",
			"lucky_color": "浅青色",
			"lucky_direction": "东南",
			"lucky_time": "午后三点",
			"lucky_item": "热拿铁",
			"wish": "把愿望拆成十分钟能动的一步。",
			"love": "发张随手拍比想半天强。",
			"study": "合上多余窗口效率翻倍。",
			"career": "先交能跑的版本。",
			"health": "每小时站起来活动两分钟。",
			"lost_item": "先摸外套口袋。",
			"tips": [
				{"is_positive": true, "title": "合并小 PR", "content": "一次过审无挑刺"},
				{"is_positive": true, "title": "准点下班", "content": "周五的合法特权"},
				{"is_positive": false, "title": "开新大坑", "content": "周一会后悔"},
				{"is_positive": false, "title": "十连抽卡", "content": "今天保底门焊死了"}
			]
		}` + "\n```",
	}
	client := startFakePersonality(t, srv)
	generator := NewPersonaFortuneGenerator(client, "michan-fortune", "openai/gpt-4.1-mini", nil)

	out, err := generator.GenerateFortune(context.Background(), FortuneContext{
		AccountID:    "11111111-1111-1111-1111-111111111111",
		Nick:         "ラムです",
		Language:     "zh-CN",
		Level:        CheckInWorse,
		LocalNow:     time.Date(2026, 12, 4, 7, 23, 0, 0, time.UTC),
		Streak:       12,
		TodayEvents:  []string{"发布 Solian 4.2"},
		RecentStatus: "修完最后一个 bug",
	})
	if err != nil {
		t.Fatalf("GenerateFortune returned error: %v", err)
	}
	if out == nil || out.Report == nil {
		t.Fatalf("GenerateFortune returned nil report")
	}
	if out.Report.Poem != "周五早起抽到凶，正好名正言顺降低期待。" {
		t.Errorf("poem = %q", out.Report.Poem)
	}
	if len(out.Tips) != 4 {
		t.Errorf("tips len = %d, want 4", len(out.Tips))
	}

	srv.mu.Lock()
	req := srv.lastReq
	srv.mu.Unlock()
	if req.GetAgentId() != "michan-fortune" || req.GetModel() != "openai/gpt-4.1-mini" {
		t.Errorf("agent/model = %q/%q", req.GetAgentId(), req.GetModel())
	}
	for _, want := range []string{"ラムです", "周五", "第 12 天", "发布 Solian 4.2", "修完最后一个 bug"} {
		if !strings.Contains(req.GetMessage(), want) {
			t.Errorf("prompt missing expected context %q", want)
		}
	}
}

func TestPersonaFortuneGeneratorErrorsOnFailureOrBadJSON(t *testing.T) {
	srv := &fakePersonalityServer{err: errors.New("upstream unavailable")}
	client := startFakePersonality(t, srv)
	generator := NewPersonaFortuneGenerator(client, "michan-fortune", "", nil)

	if _, err := generator.GenerateFortune(context.Background(), FortuneContext{Nick: "Ram", Language: "en-US"}); err == nil {
		t.Fatal("expected error when RPC fails")
	}

	srv.mu.Lock()
	srv.err = nil
	srv.reply = "not valid json at all"
	srv.mu.Unlock()
	if _, err := generator.GenerateFortune(context.Background(), FortuneContext{Nick: "Ram", Language: "en-US"}); err == nil {
		t.Fatal("expected error when reply has no JSON object")
	}
}

func TestFortuneSettingsFromMap(t *testing.T) {
	agent, mdl := FortuneSettingsFromMap(map[string]any{
		"fortuneAgent": "michan",
		"fortuneModel": "gemini-2.5-flash",
	})
	if agent != "michan" || mdl != "gemini-2.5-flash" {
		t.Fatalf("got %q/%q, want michan/gemini-2.5-flash", agent, mdl)
	}

	agent, mdl = FortuneSettingsFromMap(map[string]any{
		"fortune_agent": "shrine",
		"fortune_model": "gpt-4.1-mini",
	})
	if agent != "shrine" || mdl != "gpt-4.1-mini" {
		t.Fatalf("got %q/%q, want shrine/gpt-4.1-mini", agent, mdl)
	}
}

func TestFallbackFortuneDoesNotSpliceTipsAndRespectsLocale(t *testing.T) {
	zhAcc := &model.Account{Id: "acc-1", Nick: "ラムです", Language: "zh-CN"}
	tips := []FortuneTip{{IsPositive: true, Title: "后期", Content: "@ 60帧"}}
	zh := fallbackFortuneReport(zhAcc, false, CheckInWorse, tips)

	if strings.Contains(zh.Summary, "@ 60帧") || strings.Contains(zh.SummaryDetail, "@ 60帧") {
		t.Errorf("fallback spliced raw tip content into prose: %q / %q", zh.Summary, zh.SummaryDetail)
	}
	if zh.Wish == "后期" {
		t.Errorf("fallback copied single-word tip title into Wish")
	}

	enAcc := &model.Account{Id: "acc-2", Nick: "Ram", Language: "en-US"}
	en := fallbackFortuneReport(enAcc, false, CheckInWorse, nil)
	if strings.Contains(en.Poem, "签") || strings.Contains(en.SummaryDetail, "今日") {
		t.Errorf("English fallback returned Chinese copy: %q / %q", en.Poem, en.SummaryDetail)
	}
}

func TestPersonaFortuneGeneratorRequestsPersonalityProfile(t *testing.T) {
	srv := &fakePersonalityServer{reply: `{"poem":"Ship early","summary":"One small step"}`}
	client := startFakePersonality(t, srv)
	generator := NewPersonaFortuneGenerator(client, "michan-fortune", "", nil)

	if _, err := generator.GenerateFortune(context.Background(), FortuneContext{
		AccountID: "22222222-2222-2222-2222-222222222222",
		Language:  "en",
		LocalNow:  time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("GenerateFortune returned error: %v", err)
	}

	srv.mu.Lock()
	md, req := srv.lastMD, srv.lastReq
	srv.mu.Unlock()
	values := md.Get(fortuneProfileMetadata)
	if len(values) != 1 || values[0] != "include" {
		t.Errorf("metadata %s = %v, want [include]", fortuneProfileMetadata, values)
	}
	if got := md.Get("x-caller-service"); len(got) != 1 || got[0] != "stargate" {
		t.Errorf("x-caller-service = %v, want [stargate]", got)
	}
	if req.GetAccountId() != "22222222-2222-2222-2222-222222222222" {
		t.Errorf("account = %q", req.GetAccountId())
	}
}
