package accountevents

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"strings"
	"time"

	"src.solsynth.dev/sosys/stargate/model"
)

// Fortune tips and the deterministic fallback fortune report. When Persona is
// configured (see fortune_llm.go), daily check-ins generate personalized copy
// grounded in the user's schedule, time of day, streak and recent status; when
// Persona is absent or fails, this fallback fills the same contract cleanly
// without stitching tip fragments into prose.

const fortuneTipCount = 14

type tipText struct {
	Title   string
	Content string
}

type fortuneLocale struct {
	SpecialTitle   string
	SpecialContent string
	Positive       [fortuneTipCount]tipText
	Negative       [fortuneTipCount]tipText
}

var englishFortune = fortuneLocale{
	SpecialTitle:   "Have a Birthday Party",
	SpecialContent: "Happy Birthday, {user}!",
	Positive: [fortuneTipCount]tipText{
		{"Gacha", "Comes at your first roll"},
		{"Gaming", "Ranking up as god"},
		{"Lottery", "Never miss a first"},
		{"Speech", "Flowing at precision"},
		{"Drawing", "Expectation is envisioned"},
		{"Coding", "0 error(s), 0 warning(s)"},
		{"Shopping", "No taxes and extra fees"},
		{"Studying", "Efficiency X"},
		{"Music composing", "No need to re-listen"},
		{"Imaging", "Perfect every shot"},
		{"PCB welding", "Solders, fluxes, GO!"},
		{"After Effects", "@ 60 fps"},
		{"Drone shot", "Ready to Go"},
		{"Color grading", "In this format, at this color"},
	},
	Negative: [fortuneTipCount]tipText{
		{"Gacha", "Won't get at 80, but 200"},
		{"Gaming", "Ground's limit"},
		{"Lottery", "Zero in multiple ten"},
		{"Speech", "Be careful what you say"},
		{"Drawing", "Your pen is sticky"},
		{"Coding", "114 error(s), 514 warning(s)"},
		{"Shopping", "245% tariff"},
		{"Studying", "Studying Fatigue III"},
		{"Music composing", "FL Studio is not responding"},
		{"Imaging", "Card cannot be accessed"},
		{"PCB welding", "Hand welding"},
		{"After Effects", "Baaah!"},
		{"Drone shot", "Low battery level, Auto Landing in 16s"},
		{"Color grading", "Crummy screen now"},
	},
}

var simplifiedChineseFortune = fortuneLocale{
	SpecialTitle:   "举办生日派对",
	SpecialContent: "生日快乐，{user}！",
	Positive: [fortuneTipCount]tipText{
		{"抽卡", "一抽就中"},
		{"游戏", "封神"},
		{"抽奖", "绝不错过首抽"},
		{"配音", "行云流水"},
		{"作画", "预期被实现"},
		{"编程", "0个错误，0个警告"},
		{"购物", "无税，无额外费用"},
		{"学习", "效率X"},
		{"音乐创作", "无需重新上线"},
		{"图像处理", "每张都很完美"},
		{"手工焊接", "焊工、焊料、起飞！"},
		{"后期", "@ 60帧"},
		{"云台", "准备出发"},
		{"调色", "在此格式，进行调色"},
	},
	Negative: [fortuneTipCount]tipText{
		{"抽卡", "保底80却出200"},
		{"游戏", "地板"},
		{"抽奖", "十连没出"},
		{"配音", "慎言"},
		{"作画", "笔尖不顺畅"},
		{"编程", "114个错误，514个警告"},
		{"购物", "245%关税"},
		{"学习", "学习疲劳III"},
		{"音乐创作", "FL Studio没有响应"},
		{"图像处理", "无法读取SD卡"},
		{"手工焊接", "手工焊接"},
		{"后期", "啊啊啊！"},
		{"云台", "电量低，自动降落16秒"},
		{"调色", "屏幕现在很烂"},
	},
}

// fortuneLocaleFor selects the locale the way the C# localizer does
// (zh* -> zh-hans, everything else -> en).
func fortuneLocaleFor(language string) fortuneLocale {
	if isChineseLanguage(language) {
		return simplifiedChineseFortune
	}
	return englishFortune
}

// buildFortuneTips mirrors the C# tip generation: a birthday gets a single
// special tip, otherwise two distinct positive and two distinct negative tips
// drawn from the 14-entry catalogue.
func buildFortuneTips(account *model.Account, isBirthday bool) []FortuneTip {
	locale := fortuneLocaleFor(account.Language)
	if isBirthday {
		nick := accountDisplayName(account)
		return []FortuneTip{{
			IsPositive: true,
			Title:      locale.SpecialTitle,
			Content:    strings.ReplaceAll(locale.SpecialContent, "{user}", nick),
		}}
	}

	positiveIndices := rand.Perm(fortuneTipCount)[:2]
	negativeCandidates := make([]int, 0, fortuneTipCount-2)
	for _, index := range rand.Perm(fortuneTipCount) {
		if index != positiveIndices[0] && index != positiveIndices[1] {
			negativeCandidates = append(negativeCandidates, index)
		}
	}
	if len(negativeCandidates) < 2 {
		// Only possible with a degenerate catalogue; keep output well-formed.
		negativeCandidates = append(negativeCandidates, positiveIndices...)
	}

	tips := make([]FortuneTip, 0, 4)
	for _, index := range positiveIndices {
		tip := locale.Positive[index]
		tips = append(tips, FortuneTip{IsPositive: true, Title: tip.Title, Content: tip.Content})
	}
	for _, index := range negativeCandidates[:2] {
		tip := locale.Negative[index]
		tips = append(tips, FortuneTip{IsPositive: false, Title: tip.Title, Content: tip.Content})
	}
	return tips
}

// rollCheckInLevel mirrors the weighted distribution: 10/20/40/20/10.
func rollCheckInLevel() CheckInLevel {
	switch value := rand.IntN(100); {
	case value < 10:
		return CheckInWorst
	case value < 30:
		return CheckInWorse
	case value < 70:
		return CheckInNormal
	case value < 90:
		return CheckInBetter
	default:
		return CheckInBest
	}
}

// randPercent returns a random integer in [0, 100).
func randPercent() int { return rand.IntN(100) }

func accountDisplayName(account *model.Account) string {
	if account == nil {
		return ""
	}
	if nick := strings.TrimSpace(account.Nick); nick != "" {
		return nick
	}
	return strings.TrimSpace(account.Name)
}

func deterministicPick(seed uint64, salt uint64, options []string) string {
	if len(options) == 0 {
		return ""
	}
	h := fnv.New64a()
	var buf [16]byte
	for i := 0; i < 8; i++ {
		buf[i] = byte(seed >> (i * 8))
		buf[8+i] = byte(salt >> (i * 8))
	}
	_, _ = h.Write(buf[:])
	return options[h.Sum64()%uint64(len(options))]
}

func fortuneSeed(accountID string, localNow time.Time, level CheckInLevel) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(accountID))
	_, _ = h.Write([]byte(localNow.Format("2006-01-02")))
	_, _ = h.Write([]byte{byte(level)})
	return h.Sum64()
}

// fallbackFortuneReport produces a varied, locale-aware fallback report when
// Persona is not configured or fails. Unlike the legacy static template, it
// never splices raw tip strings into sentences or drops a single tip title
// into Wish.
func fallbackFortuneReport(account *model.Account, isBirthday bool, level CheckInLevel, tips []FortuneTip) *FortuneReport {
	return fallbackFortuneReportForContext(FortuneContext{
		AccountID:  account.Id,
		Nick:       accountDisplayName(account),
		Language:   account.Language,
		Region:     account.Region,
		Level:      level,
		IsBirthday: isBirthday,
		LocalNow:   time.Now().UTC(),
		SeedTips:   tips,
	})
}

func fallbackFortuneReportForContext(input FortuneContext) *FortuneReport {
	if isChineseLanguage(input.Language) {
		return chineseFallbackReport(input)
	}
	return englishFallbackReport(input)
}

func chineseFallbackReport(input FortuneContext) *FortuneReport {
	seed := fortuneSeed(input.AccountID, input.LocalNow, input.Level)
	weekday := chineseWeekday(input.LocalNow.Weekday())
	period := chineseTimeOfDay(input.LocalNow.Hour())

	var poem, summary, detail string
	switch {
	case input.IsBirthday || input.Level == CheckInSpecial:
		poem = "今天不谈运势，只收偏爱与蛋糕。"
		summary = fmt.Sprintf("%s，生日快乐！今天把待办往后挪一格，先过节。", input.Nick)
		detail = fmt.Sprintf("难得一年一次的正主日，%s。今天不用扮演任何高效率角色，把想吃的东西、想见的人和想买的小玩意排在最前面，剩下的琐事明天再说。", input.Nick)
	case input.Level == CheckInWorst:
		poem = deterministicPick(seed, 1, []string{
			"抽到大凶的好处是：今天可以名正言顺降低期待。",
			"签面写着别硬刚，今天适合战略性摸鱼。",
			"大凶不是倒霉预告，是系统发的免战牌。",
		})
		summary = fmt.Sprintf("%s%s签面偏硬，适合砍掉一半待办、留足缓冲。", weekday, period)
		detail = fmt.Sprintf("%s，%s%s摇到这支签反而是个好借口——今天别开新坑，也别和难缠的问题死磕。挑一件十五分钟能收尾的小活交差，剩下的时间留给摸鱼和早点收工，反而不会出错。", input.Nick, weekday, period)
	case input.Level == CheckInWorse:
		poem = deterministicPick(seed, 2, []string{
			"签面略紧，刚好把精力只留给最值的一件事。",
			"今天不适合拼运气，适合把小事干脆利落收尾。",
			"有点小逆风，正好省下力气别乱开新支线。",
		})
		summary = fmt.Sprintf("%s%s略带小逆风，收尾旧事比开新坑更省心。", weekday, period)
		detail = fmt.Sprintf("%s，%s%s抽到这支签，说明今天不适合同时应付三四条线。把最烦的那一件拆成最小一步先做完，遇到临时插队的事情先缓冲一下再答应，心里会轻松很多。", input.Nick, weekday, period)
	case input.Level == CheckInBetter:
		poem = deterministicPick(seed, 3, []string{
			"手感不错的一天，卡壳的旧事值得再试一次。",
			"风向顺手，适合把拖了几天的想法落个地。",
			"今日状态在线，小推进也能换来大痛快。",
		})
		summary = fmt.Sprintf("%s%s顺风感不错，适合推进一件一直想动的事。", weekday, period)
		detail = fmt.Sprintf("%s，%s%s这支签挺轻快。之前搁着没动的小计划或者一直想发出去的那条消息，今天趁着顺手推一步，大概率会比预想中顺利得多。", input.Nick, weekday, period)
	case input.Level == CheckInBest:
		poem = deterministicPick(seed, 4, []string{
			"大吉到手，今天该轮到好运气主动找你了。",
			"难得满格手气，想到什么就趁热去干。",
			"今日全线绿灯，大胆把想做的事摆上桌面。",
		})
		summary = fmt.Sprintf("%s%s手气拉满，适合发起新尝试或敲定好决定。", weekday, period)
		detail = fmt.Sprintf("%s，%s%s抽到大吉可别浪费在犹豫上。有想推进的合作、想发出的作品或者想约的人，今天主动迈出第一步，反馈往往会比平时更痛快。", input.Nick, weekday, period)
	default:
		poem = deterministicPick(seed, 5, []string{
			"风平浪静的一天，最适合按自己的步调过。",
			"没有大起大落，就是最好的日常手感。",
			"普通但舒服的日子，顺手把身边理清爽。",
		})
		summary = fmt.Sprintf("%s%s一切平稳，按自己的节奏把该做的事顺完。", weekday, period)
		detail = fmt.Sprintf("%s，%s%s抽到一支挺舒服的日常签。没有突如其来的大麻烦，也不必强迫自己搞出什么惊天动地的成果，顺手解决两件小事、留点时间给自己喜欢的消遣就够值了。", input.Nick, weekday, period)
	}

	if len(input.TodayEvents) > 0 {
		detail += fmt.Sprintf("（记得今天还有「%s」，留出一点转场空档。）", input.TodayEvents[0])
	} else if input.Streak >= 7 && input.Streak%7 == 0 {
		detail += fmt.Sprintf(" 顺便恭喜连签第 %d 天，这份惯性本身就很酷。", input.Streak)
	}

	return &FortuneReport{
		Version:       fortuneReportVersion,
		Poem:          poem,
		Summary:       summary,
		SummaryDetail: detail,
		Wish: deterministicPick(seed, 10, []string{
			"把愿望拆成今天能做的一个小动作，更容易接住。",
			"别一次许太大，先兑现最顺手的那一小块。",
			"想到的事趁热记下来，过两天会有好机会。",
		}),
		Love: deterministicPick(seed, 11, []string{
			"直球一句「今天过得怎么样」比闷着猜强得多。",
			"给彼此留点各自发呆的空间，气氛反而更松弛。",
			"想起谁就顺手分享一张图，不必找正式理由。",
		}),
		Study: deterministicPick(seed, 12, []string{
			"啃不动大部头就先看二十分钟笔记，够用了。",
			"把之前卡住的知识点翻出来再看一遍，会突然通透。",
			"关掉无关标签页，效率至少翻倍。",
		}),
		Career: deterministicPick(seed, 13, []string{
			"先交出能跑的版本，细节留到第二轮再打磨。",
			"把今天最关键的一件事标红，其余统统靠边。",
			"遇上模糊需求先问清边界，省得返工。",
		}),
		Health: deterministicPick(seed, 14, []string{
			"每隔一小时起身溜达两分钟，肩膀会感谢你。",
			"今天别靠第二杯浓咖啡硬撑，早点收工更管用。",
			"晚饭吃点热乎的，别拿零食凑合。",
		}),
		LostItem: deterministicPick(seed, 15, []string{
			"先摸外套口袋和背包夹层，八成藏在那。",
			"回想一下上次换手拿东西的桌面角落。",
			"大概率没丢，只是被一叠杂物盖住了。",
		}),
		LuckyColor: deterministicPick(seed, 20, []string{
			"薄荷青", "燕麦白", "雾霾蓝", "焦糖棕", "琥珀黄", "松石绿", "浅藤紫",
		}),
		LuckyDirection: deterministicPick(seed, 21, []string{
			"东南", "正东", "西南", "西北", "正南", "东北",
		}),
		LuckyTime: deterministicPick(seed, 22, []string{
			"上午十点", "午后三点", "傍晚六点", "晚饭后", "睡前一小时",
		}),
		LuckyItem: deterministicPick(seed, 23, []string{
			"降噪耳机", "热拿铁", "随手便签", "机械键盘", "护手霜", "冰美式", "帆布袋",
		}),
		LuckyAction: deterministicPick(seed, 24, []string{
			"顺手关掉浏览器里攒了一周的旧标签页。",
			"把拖了最久的那条消息回复掉，彻底清空心里挂念。",
			"下楼买一杯平时不常点的饮品换换口味。",
			"把桌面清出一块干净角落，再开始今天的活。",
		}),
		AvoidAction: deterministicPick(seed, 25, []string{
			"临近收工前临时决定重构一整块旧东西。",
			"一边刷短视频一边假装自己在休息。",
			"在饿着肚子的时候做重要决定或冲动下单。",
			"同时开五个新坑却一个都不收尾。",
		}),
		Ritual: deterministicPick(seed, 26, []string{
			"放一首喜欢的歌当今天的开场 BGM。",
			"伸个完整的懒腰再碰屏幕。",
			"倒一杯温水放在手边，给今天按个开始键。",
		}),
	}
}

func englishFallbackReport(input FortuneContext) *FortuneReport {
	seed := fortuneSeed(input.AccountID, input.LocalNow, input.Level)
	weekday := input.LocalNow.Weekday().String()
	period := englishTimeOfDay(input.LocalNow.Hour())

	var poem, summary, detail string
	switch {
	case input.IsBirthday || input.Level == CheckInSpecial:
		poem = "Skip the omen — today is strictly for cake and good company."
		summary = fmt.Sprintf("Happy birthday, %s! Push the chores to tomorrow.", input.Nick)
		detail = fmt.Sprintf("Happy birthday, %s. Put the to-do list on mute, pick the meal you actually want, and let everyone else handle the logistics today.", input.Nick)
	case input.Level == CheckInWorst:
		poem = deterministicPick(seed, 1, []string{
			"Drawing Ominous is your official pass to lower the bar today.",
			"Not a curse — just a shrine-issued permission slip to coast.",
			"Skip the heroics today; bare-minimum wins count double.",
		})
		summary = fmt.Sprintf("A gritty %s %s — trim half your list and protect your buffer.", weekday, period)
		detail = fmt.Sprintf("Pulling this slip on a %s %s is actually liberating, %s. Don't start a brand-new rabbit hole or fight a stubborn bug for three hours — knock out one small, self-contained win and call it a day.", weekday, period, input.Nick)
	case input.Level == CheckInWorse:
		poem = deterministicPick(seed, 2, []string{
			"Slight headwind today — finish one loose end and skip the detours.",
			"Save your luck for later; clean wrap-ups beat bold bets right now.",
			"A tight slip means fewer side quests and clearer boundaries.",
		})
		summary = fmt.Sprintf("Mild headwind this %s %s — wrap up old threads first.", weekday, period)
		detail = fmt.Sprintf("This %s %s favors closing loops over opening new ones, %s. Slice the most annoying task into its smallest possible piece, finish that, and decline any surprise side quests.", weekday, period, input.Nick)
	case input.Level == CheckInBetter:
		poem = deterministicPick(seed, 3, []string{
			"Good tailwind today — dust off something you paused earlier.",
			"Things click faster than usual; ride the momentum while it's warm.",
			"A light, cooperative day for shipping what's been sitting in drafts.",
		})
		summary = fmt.Sprintf("Nice tailwind this %s %s — push one stalled idea forward.", weekday, period)
		detail = fmt.Sprintf("You've got a clean %s %s ahead, %s. That message you've been meaning to send or the small feature sitting half-done is likely to land much smoother than expected if you nudge it today.", weekday, period, input.Nick)
	case input.Level == CheckInBest:
		poem = deterministicPick(seed, 4, []string{
			"Green lights across the board — make the bold move while it's hot.",
			"Top-tier draw: stop overthinking and send the thing.",
			"Lucky streak unlocked — put your favorite idea front and center.",
		})
		summary = fmt.Sprintf("Peak luck this %s %s — great time to ship or pitch something.", weekday, period)
		detail = fmt.Sprintf("Don't waste a Great Blessing on hesitation, %s. This %s %s is made for hitting publish, reaching out to someone you've been meaning to talk to, or taking a clean shot at something ambitious.", input.Nick, weekday, period)
	default:
		poem = deterministicPick(seed, 5, []string{
			"Quiet skies and zero drama — a great day to move at your own pace.",
			"No plot twists on the radar, just solid everyday mileage.",
			"A comfortable, unhurried slip for getting small things right.",
		})
		summary = fmt.Sprintf("Steady %s %s — cruise through the essentials on your own terms.", weekday, period)
		detail = fmt.Sprintf("A clean, low-friction %s %s, %s. No sudden fires to put out and no need to force a breakthrough — clear two practical items off your plate and save the rest of the day for something you actually enjoy.", weekday, period, input.Nick)
	}

	if len(input.TodayEvents) > 0 {
		detail += fmt.Sprintf(" Keep a little breathing room around \"%s\" today.", input.TodayEvents[0])
	} else if input.Streak >= 7 && input.Streak%7 == 0 {
		detail += fmt.Sprintf(" Also, congrats on a %d-day check-in streak.", input.Streak)
	}

	return &FortuneReport{
		Version:       fortuneReportVersion,
		Poem:          poem,
		Summary:       summary,
		SummaryDetail: detail,
		Wish: deterministicPick(seed, 10, []string{
			"Turn the wish into one 10-minute move today.",
			"Aim for the smallest concrete win first.",
			"Jot the idea down before it slips away.",
		}),
		Love: deterministicPick(seed, 11, []string{
			"A casual check-in text beats overthinking every time.",
			"Share a funny link or photo without needing a big reason.",
			"Give both sides a little breathing room today.",
		}),
		Study: deterministicPick(seed, 12, []string{
			"Twenty focused minutes beats two hours with ten tabs open.",
			"Revisit one confusing note from last week — it'll click faster now.",
			"Close the extra tabs before you start.",
		}),
		Career: deterministicPick(seed, 13, []string{
			"Ship the working draft first; polish on pass two.",
			"Pick one real priority and let the noise wait.",
			"Clarify vague requirements before building.",
		}),
		Health: deterministicPick(seed, 14, []string{
			"Stand up and roll your shoulders once an hour.",
			"Eat a real meal instead of snacking through the afternoon.",
			"Wrap up a little earlier instead of reaching for a late caffeine hit.",
		}),
		LostItem: deterministicPick(seed, 15, []string{
			"Check jacket pockets and bag zippers first.",
			"Look under whatever you set down last on your desk.",
			"It's probably within arm's reach of where you last sat.",
		}),
		LuckyColor: deterministicPick(seed, 20, []string{
			"Mint teal", "Oat milk", "Slate blue", "Warm amber", "Sage green", "Soft lilac",
		}),
		LuckyDirection: deterministicPick(seed, 21, []string{
			"Southeast", "East", "Southwest", "Northwest", "South", "Northeast",
		}),
		LuckyTime: deterministicPick(seed, 22, []string{
			"10:00 AM", "3:00 PM", "Golden hour", "After dinner", "Late morning",
		}),
		LuckyItem: deterministicPick(seed, 23, []string{
			"Noise-cancelling headphones", "Iced latte", "Sticky note", "Favorite mug", "Canvas tote",
		}),
		LuckyAction: deterministicPick(seed, 24, []string{
			"Close half the browser tabs you've been hoarding all week.",
			"Reply to the one message you've been putting off.",
			"Grab a drink you don't usually order on your next break.",
			"Clear one square foot of your desk before diving in.",
		}),
		AvoidAction: deterministicPick(seed, 25, []string{
			"Refactoring working code right before signing off.",
			"Doomscrolling while pretending it counts as a break.",
			"Making big purchases or decisions while hungry.",
			"Opening five new tasks without finishing one.",
		}),
		Ritual: deterministicPick(seed, 26, []string{
			"Queue up one favorite track to kick off the day.",
			"Take one proper stretch before touching the keyboard.",
			"Pour a fresh glass of water before opening your inbox.",
		}),
	}
}

// completeFortuneReport fills every empty report field from the fallback,
// mirroring CompleteFortuneReport.
func completeFortuneReport(account *model.Account, result *CheckInResult) *FortuneReport {
	fallback := fallbackFortuneReport(account, result.Level == CheckInSpecial, result.Level, result.Tips)
	return completeFortuneReportWithFallback(result.FortuneReport, fallback)
}

func completeFortuneReportWithFallback(report, fallback *FortuneReport) *FortuneReport {
	if report == nil {
		return fallback
	}
	report.Version = fortuneReportVersion
	report.Poem = pickFortuneText(report.Poem, fallback.Poem)
	report.Summary = pickFortuneText(report.Summary, fallback.Summary)
	report.SummaryDetail = pickFortuneText(report.SummaryDetail, fallback.SummaryDetail)
	report.Wish = pickFortuneText(report.Wish, fallback.Wish)
	report.Love = pickFortuneText(report.Love, fallback.Love)
	report.Study = pickFortuneText(report.Study, fallback.Study)
	report.Career = pickFortuneText(report.Career, fallback.Career)
	report.Health = pickFortuneText(report.Health, fallback.Health)
	report.LostItem = pickFortuneText(report.LostItem, fallback.LostItem)
	report.LuckyColor = pickFortuneText(report.LuckyColor, fallback.LuckyColor)
	report.LuckyDirection = pickFortuneText(report.LuckyDirection, fallback.LuckyDirection)
	report.LuckyTime = pickFortuneText(report.LuckyTime, fallback.LuckyTime)
	report.LuckyItem = pickFortuneText(report.LuckyItem, fallback.LuckyItem)
	report.LuckyAction = pickFortuneText(report.LuckyAction, fallback.LuckyAction)
	report.AvoidAction = pickFortuneText(report.AvoidAction, fallback.AvoidAction)
	report.Ritual = pickFortuneText(report.Ritual, fallback.Ritual)
	return report
}

func pickFortuneText(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
