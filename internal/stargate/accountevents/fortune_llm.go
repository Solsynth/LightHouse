package accountevents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc/metadata"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

const fortuneLLMTimeout = 15 * time.Second

// fortuneProfileMetadata asks Persona to attach the account's stored
// personality profile (DyUserProfileService data) to the completion's system
// prompt. Persona reads it out of band because the shared proto has no field
// for it.
const fortuneProfileMetadata = "x-personality-profile"

// fortuneCallContext marks a Persona Complete call so the fortune is grounded
// in the user's personality profile when Persona has one, and attributes the
// usage to Stargate.
func fortuneCallContext(ctx context.Context) context.Context {
	return metadata.AppendToOutgoingContext(ctx, fortuneProfileMetadata, "include", "x-caller-service", "stargate")
}

// FortuneContext carries the real-life signals available at check-in time so
// the LLM (and the deterministic fallback) can ground today's fortune without
// requiring extra user input.
type FortuneContext struct {
	AccountID      string
	Nick           string
	Language       string
	Region         string
	Level          CheckInLevel
	IsBirthday     bool
	LocalNow       time.Time
	Streak         int
	TodayEvents    []string
	UpcomingEvents []string
	NotableDays    []string
	RecentStatus   string
	ProfileBio     string
	SeedTips       []FortuneTip
}

// GeneratedFortune is the structured output of a FortuneGenerator call.
type GeneratedFortune struct {
	Report *FortuneReport
	Tips   []FortuneTip
}

// FortuneGenerator produces a personalized daily fortune report (and optional
// context-aware tips) for a check-in.
type FortuneGenerator interface {
	GenerateFortune(ctx context.Context, input FortuneContext) (*GeneratedFortune, error)
}

// PersonaFortuneGenerator calls Persona's stateless DyPersonalityService/Complete
// RPC to generate a daily fortune grounded in the user's real-life context.
type PersonaFortuneGenerator struct {
	Client  gen.DyPersonalityServiceClient
	AgentID string
	Model   string
	Timeout time.Duration
	Log     *slog.Logger
}

// FortuneSettingsFromMap extracts `fortuneAgent` and `fortuneModel` from the
// module's settings map, accepting both camelCase and snake_case keys.
func FortuneSettingsFromMap(raw map[string]any) (agent, model string) {
	if raw == nil {
		return "", ""
	}
	for _, key := range []string{"fortuneAgent", "fortune_agent"} {
		if value, ok := raw[key].(string); ok {
			agent = strings.TrimSpace(value)
			break
		}
	}
	for _, key := range []string{"fortuneModel", "fortune_model"} {
		if value, ok := raw[key].(string); ok {
			model = strings.TrimSpace(value)
			break
		}
	}
	return agent, model
}

// NewPersonaFortuneGenerator returns nil when either the Persona client or
// agent ID is missing so callers can treat a nil generator as disabled.
func NewPersonaFortuneGenerator(client gen.DyPersonalityServiceClient, agentID, model string, log *slog.Logger) *PersonaFortuneGenerator {
	agentID = strings.TrimSpace(agentID)
	if client == nil || agentID == "" {
		return nil
	}
	if log == nil {
		log = slog.Default()
	}
	return &PersonaFortuneGenerator{
		Client:  client,
		AgentID: agentID,
		Model:   strings.TrimSpace(model),
		Timeout: fortuneLLMTimeout,
		Log:     log,
	}
}

// GenerateFortune requests one structured JSON fortune from Persona.
func (g *PersonaFortuneGenerator) GenerateFortune(ctx context.Context, input FortuneContext) (*GeneratedFortune, error) {
	if g == nil || g.Client == nil || g.AgentID == "" {
		return nil, fmt.Errorf("fortune generator not configured")
	}
	timeout := g.Timeout
	if timeout <= 0 {
		timeout = fortuneLLMTimeout
	}
	callCtx, cancel := context.WithTimeout(fortuneCallContext(ctx), timeout)
	defer cancel()

	request := &gen.DyCompletePersonalityRequest{
		AgentId:   g.AgentID,
		AccountId: input.AccountID,
		Message:   buildFortunePrompt(input),
	}
	if g.Model != "" {
		model := g.Model
		request.Model = &model
	}

	reply, err := g.Client.Complete(callCtx, request)
	if err != nil {
		return nil, err
	}
	return parseGeneratedFortune(reply.GetContent())
}

type fortuneLLMPayload struct {
	Poem           string       `json:"poem"`
	Summary        string       `json:"summary"`
	SummaryDetail  string       `json:"summary_detail"`
	LuckyAction    string       `json:"lucky_action"`
	AvoidAction    string       `json:"avoid_action"`
	Ritual         string       `json:"ritual"`
	LuckyColor     string       `json:"lucky_color"`
	LuckyDirection string       `json:"lucky_direction"`
	LuckyTime      string       `json:"lucky_time"`
	LuckyItem      string       `json:"lucky_item"`
	Wish           string       `json:"wish"`
	Love           string       `json:"love"`
	Study          string       `json:"study"`
	Career         string       `json:"career"`
	Health         string       `json:"health"`
	LostItem       string       `json:"lost_item"`
	Tips           []FortuneTip `json:"tips"`
}

func parseGeneratedFortune(raw string) (*GeneratedFortune, error) {
	cleaned := extractJSONObject(raw)
	if cleaned == "" {
		return nil, fmt.Errorf("fortune completion contained no JSON object")
	}
	var payload fortuneLLMPayload
	if err := json.Unmarshal([]byte(cleaned), &payload); err != nil {
		return nil, fmt.Errorf("decode fortune JSON: %w", err)
	}
	report := &FortuneReport{
		Version:        fortuneReportVersion,
		Poem:           strings.TrimSpace(payload.Poem),
		Summary:        strings.TrimSpace(payload.Summary),
		SummaryDetail:  strings.TrimSpace(payload.SummaryDetail),
		Wish:           strings.TrimSpace(payload.Wish),
		Love:           strings.TrimSpace(payload.Love),
		Study:          strings.TrimSpace(payload.Study),
		Career:         strings.TrimSpace(payload.Career),
		Health:         strings.TrimSpace(payload.Health),
		LostItem:       strings.TrimSpace(payload.LostItem),
		LuckyColor:     strings.TrimSpace(payload.LuckyColor),
		LuckyDirection: strings.TrimSpace(payload.LuckyDirection),
		LuckyTime:      strings.TrimSpace(payload.LuckyTime),
		LuckyItem:      strings.TrimSpace(payload.LuckyItem),
		LuckyAction:    strings.TrimSpace(payload.LuckyAction),
		AvoidAction:    strings.TrimSpace(payload.AvoidAction),
		Ritual:         strings.TrimSpace(payload.Ritual),
	}
	if report.Poem == "" && report.Summary == "" && report.SummaryDetail == "" {
		return nil, fmt.Errorf("fortune JSON had no usable headline or guidance")
	}

	var validTips []FortuneTip
	posCount, negCount := 0, 0
	for _, tip := range payload.Tips {
		title := strings.TrimSpace(tip.Title)
		content := strings.TrimSpace(tip.Content)
		if title == "" || content == "" {
			continue
		}
		if tip.IsPositive {
			if posCount >= 2 {
				continue
			}
			posCount++
		} else {
			if negCount >= 2 {
				continue
			}
			negCount++
		}
		validTips = append(validTips, FortuneTip{
			IsPositive: tip.IsPositive,
			Title:      title,
			Content:    content,
		})
	}
	if posCount == 0 || negCount == 0 {
		validTips = nil
	}

	return &GeneratedFortune{
		Report: report,
		Tips:   validTips,
	}, nil
}

// extractJSONObject pulls the outermost JSON object out of a completion,
// tolerating markdown code fences or brief leading/trailing prose.
func extractJSONObject(raw string) string {
	trimmed := strings.TrimSpace(raw)
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end <= start {
		return ""
	}
	return trimmed[start : end+1]
}

func isChineseLanguage(language string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(language)), "zh")
}

func buildFortunePrompt(input FortuneContext) string {
	if isChineseLanguage(input.Language) {
		return buildChineseFortunePrompt(input)
	}
	return buildEnglishFortunePrompt(input)
}

func chineseLevelName(level CheckInLevel) string {
	switch level {
	case CheckInWorst:
		return "大凶"
	case CheckInWorse:
		return "凶"
	case CheckInNormal:
		return "中吉"
	case CheckInBetter:
		return "吉"
	case CheckInBest:
		return "大吉"
	case CheckInSpecial:
		return "生日特别签"
	default:
		return "中吉"
	}
}

func englishLevelName(level CheckInLevel) string {
	switch level {
	case CheckInWorst:
		return "Ominous (Worst)"
	case CheckInWorse:
		return "Unlucky (Worse)"
	case CheckInNormal:
		return "Steady (Normal)"
	case CheckInBetter:
		return "Favorable (Better)"
	case CheckInBest:
		return "Great Blessing (Best)"
	case CheckInSpecial:
		return "Birthday Special"
	default:
		return "Steady (Normal)"
	}
}

func chineseWeekday(day time.Weekday) string {
	switch day {
	case time.Monday:
		return "周一"
	case time.Tuesday:
		return "周二"
	case time.Wednesday:
		return "周三"
	case time.Thursday:
		return "周四"
	case time.Friday:
		return "周五"
	case time.Saturday:
		return "周六"
	default:
		return "周日"
	}
}

func chineseTimeOfDay(hour int) string {
	switch {
	case hour < 5:
		return "深夜"
	case hour < 9:
		return "清晨"
	case hour < 12:
		return "上午"
	case hour < 14:
		return "中午"
	case hour < 18:
		return "下午"
	case hour < 22:
		return "晚上"
	default:
		return "夜深"
	}
}

func englishTimeOfDay(hour int) string {
	switch {
	case hour < 5:
		return "late night"
	case hour < 9:
		return "early morning"
	case hour < 12:
		return "morning"
	case hour < 14:
		return "midday"
	case hour < 18:
		return "afternoon"
	case hour < 22:
		return "evening"
	default:
		return "late night"
	}
}

func buildChineseFortunePrompt(input FortuneContext) string {
	var b strings.Builder
	b.WriteString("请用你平时说话的口吻，为用户写今天的每日签到签文。\n")
	b.WriteString("请严格只输出一个合法 JSON 对象，不要包含 Markdown 代码块或任何额外解释。\n\n")
	b.WriteString("【用户与今日现实线索（自然融入，轻描淡写，切忌像监控一样逐条报菜名）】\n")
	fmt.Fprintf(&b, "- 称呼：%s\n", input.Nick)
	fmt.Fprintf(&b, "- 签等：%s\n", chineseLevelName(input.Level))
	fmt.Fprintf(&b, "- 本地时间：%s %s %02d:%02d（%s）\n",
		input.LocalNow.Format("2006-01-02"),
		chineseWeekday(input.LocalNow.Weekday()),
		input.LocalNow.Hour(),
		input.LocalNow.Minute(),
		chineseTimeOfDay(input.LocalNow.Hour()),
	)
	if input.Streak > 0 {
		fmt.Fprintf(&b, "- 连续签到：第 %d 天\n", input.Streak)
	}
	if input.IsBirthday {
		b.WriteString("- 特殊日子：今天是用户生日！\n")
	}
	if len(input.NotableDays) > 0 {
		fmt.Fprintf(&b, "- 今日节气/节日：%s\n", strings.Join(input.NotableDays, "、"))
	}
	if len(input.TodayEvents) > 0 {
		fmt.Fprintf(&b, "- 今日日程：%s\n", strings.Join(input.TodayEvents, "；"))
	}
	if len(input.UpcomingEvents) > 0 {
		fmt.Fprintf(&b, "- 近期倒数：%s\n", strings.Join(input.UpcomingEvents, "；"))
	}
	if input.RecentStatus != "" {
		fmt.Fprintf(&b, "- 最近状态：%s\n", input.RecentStatus)
	}
	if input.ProfileBio != "" {
		fmt.Fprintf(&b, "- 个人简介：%s\n", input.ProfileBio)
	}

	b.WriteString("\n【写作风格与硬性要求】\n")
	b.WriteString("1. 禁止鸡汤、星座套话和 AI 文风：不要出现「稳住节奏」「不必急着证明自己」「留意休息和饮水」「温柔表达比反复猜测更有力量」「保持积极心态」「循序渐进」「顺其自然」「松弛感」「烟火气」「情绪价值」「底色」「恰如其分」「悄然」「愿你……」「不妨……」；不要用「不是……而是……」「与其说……不如说……」这类转折套句，不要用破折号「——」，不要写矫情比喻或拔高总结。\n")
	b.WriteString("2. 凶/大凶签带点冷幽默，给用户今天名正言顺降低期待、少揽麻烦的理由，不要说教。\n")
	b.WriteString("3. 像熟人顺口聊天那样说人话，全卡口吻统一，句子干净利落，不要上半段像古文大师、下半段像段子手。\n")
	b.WriteString("4. 字段分工明确、不要互相复读：\n")
	b.WriteString("   - poem：1 句简短具体的今日短签（12~26字，用于卡片主标题，贴合今天是周几/时段/签等）。\n")
	b.WriteString("   - summary：1 句精炼副标题（15~32字，也会显示在首页小卡片上）。\n")
	b.WriteString("   - summary_detail：今日一签正文（85~140字），连贯自然的一小段话，结合现实线索（如早起/熬夜、周五、日程、连签），直接聊今天的安排和状态。\n")
	b.WriteString("   - lucky_action：今天顺手就能完成的一件具体小事（15~32字，具体不空泛）。\n")
	b.WriteString("   - avoid_action：今天最好避开的一件具体坑事（15~32字）。\n")
	b.WriteString("   - ritual：一个轻松的今日小动作（15~30字）。\n")
	b.WriteString("   - tips：4 条现代老黄历风格「宜/忌」（2 条 is_positive=true，2 条 is_positive=false），title 2~6 字，content 4~14 字，直白有趣、贴近日常。\n")
	b.WriteString("   - lucky_color / lucky_time / lucky_item / lucky_direction：简短日常（2~8字，例如「薄荷绿」「午后三点」「冰美式」「东南」）。\n")
	b.WriteString("   - wish / love / study / career / health / lost_item：各 1 句简短具体的补充（12~24字），避免空洞套话。\n\n")
	b.WriteString(`【输出 JSON 模板】
{
  "poem": "",
  "summary": "",
  "summary_detail": "",
  "lucky_action": "",
  "avoid_action": "",
  "ritual": "",
  "lucky_color": "",
  "lucky_direction": "",
  "lucky_time": "",
  "lucky_item": "",
  "wish": "",
  "love": "",
  "study": "",
  "career": "",
  "health": "",
  "lost_item": "",
  "tips": [
    {"is_positive": true, "title": "", "content": ""},
    {"is_positive": true, "title": "", "content": ""},
    {"is_positive": false, "title": "", "content": ""},
    {"is_positive": false, "title": "", "content": ""}
  ]
}`)
	return b.String()
}

func buildEnglishFortunePrompt(input FortuneContext) string {
	var b strings.Builder
	b.WriteString("Write today's daily check-in fortune slip in your own natural voice.\n")
	b.WriteString("Reply with ONLY one valid JSON object, with no Markdown fences and no extra commentary.\n\n")
	b.WriteString("Context signals (weave in lightly and naturally; never list them back robotically):\n")
	fmt.Fprintf(&b, "- Name: %s\n", input.Nick)
	fmt.Fprintf(&b, "- Drawn tier: %s\n", englishLevelName(input.Level))
	fmt.Fprintf(&b, "- Local time: %s (%s), %02d:%02d (%s)\n",
		input.LocalNow.Format("2006-01-02"),
		input.LocalNow.Weekday().String(),
		input.LocalNow.Hour(),
		input.LocalNow.Minute(),
		englishTimeOfDay(input.LocalNow.Hour()),
	)
	if input.Streak > 0 {
		fmt.Fprintf(&b, "- Check-in streak: day %d\n", input.Streak)
	}
	if input.IsBirthday {
		b.WriteString("- Special occasion: today is the user's birthday!\n")
	}
	if len(input.NotableDays) > 0 {
		fmt.Fprintf(&b, "- Notable day(s): %s\n", strings.Join(input.NotableDays, ", "))
	}
	if len(input.TodayEvents) > 0 {
		fmt.Fprintf(&b, "- Today's calendar: %s\n", strings.Join(input.TodayEvents, "; "))
	}
	if len(input.UpcomingEvents) > 0 {
		fmt.Fprintf(&b, "- Coming up soon: %s\n", strings.Join(input.UpcomingEvents, "; "))
	}
	if input.RecentStatus != "" {
		fmt.Fprintf(&b, "- Recent status: %s\n", input.RecentStatus)
	}
	if input.ProfileBio != "" {
		fmt.Fprintf(&b, "- Profile bio: %s\n", input.ProfileBio)
	}

	b.WriteString("\nStyle rules:\n")
	b.WriteString("1. Ban generic horoscope clichés and AI-writing habits: no \"stay positive\", \"take it slow\", \"drink water and rest\", \"trust the process\", \"small steps lead to big results\", no \"not X, but Y\" framing, no em dashes, and no lofty moralizing closers.\n")
	b.WriteString("2. Give Ominous/Unlucky draws dry humor and permission to lower expectations rather than preachy self-help advice.\n")
	b.WriteString("3. Keep one cohesive, plain-spoken voice across every field, and never repeat the same advice across fields.\n")
	b.WriteString("4. Field roles:\n")
	b.WriteString("   - poem: 1 punchy, memorable headline line (6-16 words) that fits today's weekday/time/tier.\n")
	b.WriteString("   - summary: 1 crisp subtitle (8-18 words, also shown on the dashboard widget).\n")
	b.WriteString("   - summary_detail: 1 cohesive paragraph (45-85 words) that feels written specifically for today's moment.\n")
	b.WriteString("   - lucky_action: 1 concrete, low-friction micro-action for today (6-16 words).\n")
	b.WriteString("   - avoid_action: 1 specific trap to skip today (6-16 words).\n")
	b.WriteString("   - ritual: 1 light, tactile tiny ritual (6-15 words).\n")
	b.WriteString("   - tips: 4 punchy almanac-style Do/Don't entries (2 with is_positive=true, 2 with is_positive=false), short title (1-3 words) + witty content (2-7 words).\n")
	b.WriteString("   - lucky_color / lucky_time / lucky_item / lucky_direction: brief, vivid phrases (1-4 words).\n")
	b.WriteString("   - wish / love / study / career / health / lost_item: 1 concise, non-generic line each (6-14 words).\n\n")
	b.WriteString(`JSON schema:
{
  "poem": "",
  "summary": "",
  "summary_detail": "",
  "lucky_action": "",
  "avoid_action": "",
  "ritual": "",
  "lucky_color": "",
  "lucky_direction": "",
  "lucky_time": "",
  "lucky_item": "",
  "wish": "",
  "love": "",
  "study": "",
  "career": "",
  "health": "",
  "lost_item": "",
  "tips": [
    {"is_positive": true, "title": "", "content": ""},
    {"is_positive": true, "title": "", "content": ""},
    {"is_positive": false, "title": "", "content": ""},
    {"is_positive": false, "title": "", "content": ""}
  ]
}`)
	return b.String()
}
