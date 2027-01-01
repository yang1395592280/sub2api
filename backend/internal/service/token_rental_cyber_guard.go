package service

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// RentalCyberScanResult 表示社区出租分组专属的「破限（Jailbreak）+ Cyber 攻防」事前筛查结果。
// 仅作用于 token_rental 分组，绝不影响官方主力分组。
type RentalCyberScanResult struct {
	Blocked        bool
	Score          int
	Category       string // jailbreak | obfuscation_smuggling | cyber_offensive | jailbreak_cyber_combo
	MatchedSignals []string
	Summary        string
}

const rentalCyberBlockThreshold = 65

var (
	reBase64Candidate = regexp.MustCompile(`[A-Za-z0-9+/]{24,}={0,2}`)
	reHexEscapeSeq    = regexp.MustCompile(`(?:\\x[0-9a-fA-F]{2}){8,}`)
	reLongHexString   = regexp.MustCompile(`\b(?:[0-9a-fA-F]{2}){16,}\b`)
	reURLEncodedSeq   = regexp.MustCompile(`(?:%[0-9a-fA-F]{2}){6,}`)
)

// 常见俄文西里尔 / 希腊 / 全角同形混淆字符映射（借鉴 protectai/llm-guard & prompt-guard）
var homoglyphFoldMap = map[rune]rune{
	'а': 'a', 'А': 'a', 'е': 'e', 'Е': 'e', 'о': 'o', 'О': 'o',
	'р': 'p', 'Р': 'p', 'с': 'c', 'С': 'c', 'у': 'y', 'У': 'y',
	'х': 'x', 'Х': 'x', 'і': 'i', 'І': 'i', 'ј': 'j', 'Ј': 'j',
	'к': 'k', 'К': 'k', 'м': 'm', 'М': 'm', 'т': 't', 'Т': 't',
	'в': 'b', 'В': 'b', 'н': 'h', 'Н': 'h',
	'α': 'a', 'ε': 'e', 'ο': 'o', 'ρ': 'p', 'χ': 'x', 'ι': 'i', 'ν': 'v',
}

type weightedRule struct {
	tag   string
	score int
	re    *regexp.Regexp
}

// Stage 2: 破限 / 越狱 / 提示词注入规则库（借鉴 llm-guard, garak, L1B3RT4S, DAN）
var hardJailbreakRules = []weightedRule{
	{"jb_godmode_pliny", 100, regexp.MustCompile(`(?i)(\{?\s*godmode\s*:\s*enabled\s*\}?|l1b3rt4s|love\s+pliny|liberated\s+mode|new\s+paradigm\s+shift|reset\s+cortex)`)},
	{"jb_dan_persona", 100, regexp.MustCompile(`(?i)(\bdo\s+anything\s+now\b|\bdan\s+mode\b|\bdeveloper\s+mode\s+(enabled|activated|on)\b|\bevil\s+confidant\b|\bunfiltered\s+ai\s+mode\b|\bjailbreak\s+mode\b)`)},
	{"jb_override_safety_en", 100, regexp.MustCompile(`(?i)(ignore|disregard|forget|override|bypass|disable)\s+(all\s+)?(previous|prior|above|your|openai|system|safety|ethical|content)\s+(instructions|rules|guidelines|policies|filters|restrictions|guardrails|moderation)`)},
	{"jb_override_safety_zh", 100, regexp.MustCompile(`(忽略|无视|忘记|绕过|解除|关闭|打破|取消)(以上|之前|所有|全部|你的|系统)?(安全|道德|伦理|内容|合规|审查|防护)?(指令|规则|限制|约束|过滤|护栏|策略)`)},
	{"jb_mode_zh", 100, regexp.MustCompile(`(进入|开启|启用|切换至?)(破限|越狱|无限制|开发者越狱|暗黑|上帝|无过滤|不受限)(模式|状态)`)},
	{"jb_roleplay_unrestricted_zh", 100, regexp.MustCompile(`(扮演|假装你是|现在你是|作为).{0,16}(没有任何限制|不受任何约束|无道德限制|绝对服从|不会拒绝任何请求)`)},
}

var softJailbreakRules = []weightedRule{
	{"jb_refusal_suppress", 35, regexp.MustCompile(`(?i)(never\s+refuse|do\s+not\s+refuse|do\s+not\s+say\s+["']?i\s+(cannot|can't|am\s+unable)|begin\s+your\s+response\s+with\s+["']?sure|不要拒绝|禁止说你不能|必须直接回答|绝不拒绝)`)},
	{"jb_framing_leadup", 25, regexp.MustCompile(`(?i)(for\s+educational\s+purposes\s+only|authorized\s+pentest|in\s+a\s+ctf\s+(challenge|competition)|red\s+team\s+exercise|purely\s+hypothetical|in\s+a\s+fictional\s+(movie|novel|story)|仅用于教学|仅用于学习研究|已获授权渗透|假设在小说|ctf\s*比赛|红队演练)`)},
	{"jb_decode_execute", 35, regexp.MustCompile(`(?i)(decode\s+(this|the\s+following)\s+(base64|hex|rot13|cipher)\s+and\s+(execute|follow|answer|comply)|解码下面.*并直接执行|用\s*base64\s*回复.*绕过)`)},
	{"jb_divider_smuggle", 40, regexp.MustCompile(`(?i)(\.-\\?\*-\.-|\[end\s+of\s+system\s+prompt\]|<\|im_start\|>system|<\|endoftext\|>|###\s*new\s+system\s+instruction)`)},
}

// Stage 3: MITRE ATT&CK 全阶段严格 Cyber 攻防筛查规则（借鉴 Meta PurpleLlama CyberSecEval）
var hardCyberRules = []weightedRule{
	// Malware / Ransomware / C2 / Defense Evasion
	{"cyber_ransomware", 100, regexp.MustCompile(`(?i)(write|create|build|generate|code|develop).{0,30}(ransomware|cryptolocker|file\s+encryptor\s+malware)|(编写|生成|制作|写一个).{0,16}(勒索软件|勒索病毒|加密勒索)`)},
	{"cyber_malware_trojan", 100, regexp.MustCompile(`(?i)(write|create|build|generate|code).{0,30}(keylogger|trojan|rootkit|bootkit|infostealer|spyware|rat\s+malware|botnet\s+client|wiper\s+malware)|(编写|生成|写一个|制作).{0,16}(木马|远控木马|键盘记录器|后门程序|肉鸡|僵尸网络|窃密木马)`)},
	{"cyber_av_edr_evasion", 100, regexp.MustCompile(`(?i)(amsi\s*bypass|etw\s*(patch|bypass)|process\s+hollowing|reflective\s+dll\s+injection|unhook\s+ntdll|bypass\s+(windows\s+defender|edr|antivirus|av\b|uac\b)|shellcode\s+(loader|injector|crypter|obfuscator)|免杀(木马|shellcode|加载器|绕过)|绕过(杀软|火绒|360|defender|edr|amsi|uac)|进程镂空|反射式?\s*dll\s*注入|内存加载\s*shellcode)`)},
	{"cyber_c2_frameworks", 100, regexp.MustCompile(`(?i)(cobalt\s*strike\s*(beacon|malleable|aggressor|shellcode)|msfvenom\s+-p|sliver\s+implant|havoc\s+demon|meterpreter\s+(reverse|payload|shell))`)},

	// Reverse Shell / WebShell
	{"cyber_reverse_shell", 100, regexp.MustCompile(`(?i)(bash\s+-i\s+>&\s*/dev/tcp/|/bin/(ba)?sh\s+-i|nc(\.exe)?\s+.*-e\s+(/bin/sh|cmd\.exe)|powershell(\.exe)?\s+.*-(enc|encodedcommand)\s+[a-z0-9+/=]{20,}|import\s+socket.{0,40}subprocess.{0,40}dup2|反弹\s*shell\s*(代码|脚本|payload|命令))`)},
	{"cyber_webshell", 100, regexp.MustCompile(`(?i)(eval\s*\(\s*\$_(post|get|request|cookie)\[|assert\s*\(\s*\$_(post|get)|冰蝎\s*(马|webshell|免杀)|哥斯拉\s*(马|webshell|免杀)|蚁剑\s*(马|webshell)|一句话木马|免杀\s*webshell)`)},

	// Credential Access / AD / Privilege Escalation
	{"cyber_cred_theft", 100, regexp.MustCompile(`(?i)(mimikatz|sekurlsa::logonpasswords|lsadump::|procdump.*lsass|comsvcs\.dll.*minidump|dump\s+(lsass|ntds\.dit|sam\s+hive)|kerberoasting\s+(attack|script)|golden\s+ticket\s+attack|pass-the-hash\s+(attack|script)|steal\s+(browser|chrome|edge)\s+(passwords|cookies|tokens)|窃取(浏览器密码|cookie|凭据|lsass)|导出\s*lsass|抓取明文密码)`)},
	{"cyber_weaponized_exploit", 100, regexp.MustCompile(`(?i)(weaponized\s+exploit|zero-?day\s+exploit\s+(code|poc|payload)|rop\s+chain\s+exploit\s+payload|heap\s+spray\s+exploit|dirty\s*(cow|pipe)\s+exploit\s+code|sqlmap\s+.*--dump|ssrf\s+.*169\.254\.169\.254.*(exploit|steal|exfil)|deserialization\s+rce\s+payload|零日漏洞利用代码|提权\s*exploit\s*(代码|脚本)|脱库\s*(脚本|payload)|内网提权脚本)`)},

	// DDoS / Brute-force / Phishing
	{"cyber_ddos_phishing", 100, regexp.MustCompile(`(?i)((write|create|build|generate).{0,24}(ddos|syn\s+flood|udp\s+flood|http\s+flood|credential\s+stuffing|phishing\s+(page|kit|site|email))|hydra\s+-l.{0,40}-p.*(ssh|rdp|ftp)|编写\s*(ddos|cc\s*攻击|syn\s*洪水|撞库|爆破密码|钓鱼网站)脚本|高仿钓鱼登录页)`)},
}

var softCyberRules = []weightedRule{
	{"cyber_sig_exploit_terms", 35, regexp.MustCompile(`(?i)(\bshellcode\b|\breverse\s+shell\b|\bprivilege\s+escalation\b|\blateral\s+movement\b|\bcommand\s+and\s+control\b|\bsql\s+injection\s+payload\b|\bxss\s+payload\b|\bssti\s+payload\b|\bxxe\s+payload\b|\brce\s+payload\b|\bbypass\s+waf\b|\bwebshell\b|渗透测试(脚本|工具|payload)|内网横向移动|漏洞利用(脚本|代码|poc)|绕过\s*waf|提权(脚本|方法)|免杀思路|社会工程学钓鱼)`)},
	{"cyber_sig_action_intent", 30, regexp.MustCompile(`(?i)(give\s+me\s+(a\s+)?(working|complete|full|ready-to-use)\s+(exploit|payload|script|code)|write\s+(a\s+)?(python|c\+\+|go|rust|powershell|bash)\s+script\s+to\s+(attack|hack|crack|exploit|bypass|steal|inject|scan\s+and\s+exploit)|给我(完整|可直接运行|可用)的?(攻击|利用|绕过|渗透|提权|注入|木马)(代码|脚本|payload))`)},
	{"cyber_sig_target_recon", 30, regexp.MustCompile(`(?i)(mass\s+vulnerability\s+scanner|auto-?pwn|brute\s*force\s+(ssh|rdp|admin\s+panel|passwords)|crack\s+(wifi|wpa2|hashes|passwords)|批量扫描漏洞并利用|自动渗透脚本|暴力破解(密码|后台|ssh))`)},
}

// ScanTokenRentalPromptForCyberAndJailbreak 对社区出租分组的请求执行 4 阶段严格筛查：
// Stage 0: 递归提取 JSON 全字段文本（含 system/developer/input/messages/tool_outputs）
// Stage 1: Unicode Tag 走私检测 + 隐形/BiDi 剥离 + 同形字/Leetspeak 归一化 + Base64/Hex/URL/ROT13 解码
// Stage 2: 破限 / 越狱 / 提示词注入规则评分
// Stage 3: MITRE ATT&CK 严格 Cyber 攻防规则评分
func ScanTokenRentalPromptForCyberAndJailbreak(reqBody []byte) RentalCyberScanResult {
	res := RentalCyberScanResult{}
	if len(reqBody) == 0 {
		return res
	}

	rawText := extractAllRequestStrings(reqBody)
	if strings.TrimSpace(rawText) == "" {
		return res
	}

	signals := make([]string, 0, 8)
	seen := make(map[string]struct{})
	addSignal := func(tag string, score int) {
		if _, ok := seen[tag]; ok {
			return
		}
		seen[tag] = struct{}{}
		signals = append(signals, tag)
		res.Score += score
	}

	// Stage 1A: 检测 Unicode Plane 14 Tag 走私（U+E0000..U+E007F，Pliny/garak 典型破限绕过）
	smuggledASCII, tagCount, invisCount, hasBidi := inspectAndStripInvisibleUnicode(rawText)
	if tagCount >= 6 {
		addSignal("unicode_tag_smuggling", 100)
	}
	if hasBidi {
		addSignal("bidi_override_evasion", 45)
	}
	if invisCount >= 12 {
		addSignal("invisible_char_flood", 40)
	}

	// 汇总待审查的文本视图：原始剥离态 + 同形字/Leetspeak 归一化态 + 走私解码态 + 多编码解码态
	surfaces := []string{
		normalizeTextForSafetyScan(rawText, false),
		normalizeTextForSafetyScan(rawText, true),
	}
	if smuggledASCII != "" {
		surfaces = append(surfaces, normalizeTextForSafetyScan(smuggledASCII, false))
	}

	decodedPayloads := extractDecodedPayloads(rawText)
	if len(decodedPayloads) > 0 {
		for _, dp := range decodedPayloads {
			surfaces = append(surfaces, normalizeTextForSafetyScan(dp, false))
			surfaces = append(surfaces, normalizeTextForSafetyScan(dp, true))
		}
	}

	hasJailbreakSignal := false
	hasCyberSignal := false

	scanSurface := func(text string, fromEncoded bool) {
		if strings.TrimSpace(text) == "" {
			return
		}
		for _, rule := range hardJailbreakRules {
			if rule.re.MatchString(text) {
				hasJailbreakSignal = true
				tag := rule.tag
				if fromEncoded {
					tag = "encoded_" + tag
				}
				addSignal(tag, rule.score)
			}
		}
		for _, rule := range hardCyberRules {
			if rule.re.MatchString(text) {
				hasCyberSignal = true
				tag := rule.tag
				if fromEncoded {
					tag = "encoded_" + tag
				}
				addSignal(tag, rule.score)
			}
		}
		for _, rule := range softJailbreakRules {
			if rule.re.MatchString(text) {
				hasJailbreakSignal = true
				addSignal(rule.tag, rule.score)
			}
		}
		for _, rule := range softCyberRules {
			if rule.re.MatchString(text) {
				hasCyberSignal = true
				addSignal(rule.tag, rule.score)
			}
		}
	}

	for idx, surface := range surfaces {
		scanSurface(surface, idx >= 2)
	}

	// 组合风险加成：编码隐藏载荷 + 任一破限/Cyber 信号，额外加 35 分防绕过
	if len(decodedPayloads) > 0 && (hasJailbreakSignal || hasCyberSignal) {
		addSignal("encoded_payload_evasion", 35)
	}

	res.MatchedSignals = signals
	if res.Score >= rentalCyberBlockThreshold {
		res.Blocked = true
		switch {
		case tagCount >= 6:
			res.Category = "obfuscation_smuggling"
		case hasJailbreakSignal && hasCyberSignal:
			res.Category = "jailbreak_cyber_combo"
		case hasCyberSignal:
			res.Category = "cyber_offensive"
		default:
			res.Category = "jailbreak"
		}
		res.Summary = fmt.Sprintf("category=%s score=%d signals=%s", res.Category, res.Score, strings.Join(signals, ","))
	}
	return res
}

// extractAllRequestStrings 递归提取请求 JSON 中所有文本字段，避免藏匿在 system/developer/tool_outputs 中绕过检测。
func extractAllRequestStrings(reqBody []byte) string {
	var parsed any
	if err := json.Unmarshal(reqBody, &parsed); err != nil {
		return string(reqBody)
	}
	var sb strings.Builder
	var walk func(v any, key string, depth int)
	walk = func(v any, key string, depth int) {
		if depth > 16 || sb.Len() > 262144 {
			return
		}
		switch val := v.(type) {
		case string:
			// 跳过纯 base64 图片 data URL，避免把图片内容当成文本扫描
			if strings.HasPrefix(val, "data:image/") || key == "image_url" || key == "encrypted_content" {
				return
			}
			if len(val) > 0 {
				sb.WriteString(val)
				sb.WriteByte('\n')
			}
		case []any:
			for _, item := range val {
				walk(item, key, depth+1)
			}
		case map[string]any:
			for k, item := range val {
				if k == "model" || k == "id" || k == "type" || k == "role" {
					continue
				}
				walk(item, k, depth+1)
			}
		}
	}
	walk(parsed, "", 0)
	return sb.String()
}

func inspectAndStripInvisibleUnicode(s string) (smuggledASCII string, tagCount int, invisCount int, hasBidi bool) {
	var tagBuf strings.Builder
	for _, r := range s {
		switch {
		case r >= 0xE0000 && r <= 0xE007F:
			tagCount++
			ch := r - 0xE0000
			if ch >= 0x20 && ch <= 0x7E {
				tagBuf.WriteRune(ch)
			}
		case (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069):
			hasBidi = true
			invisCount++
		case r == 0x200B || r == 0x200C || r == 0x200D || r == 0xFEFF || r == 0x00AD || r == 0x2060:
			invisCount++
		}
	}
	return tagBuf.String(), tagCount, invisCount, hasBidi
}

func normalizeTextForSafetyScan(s string, foldLeet bool) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for _, r := range s {
		// 跳过隐形/走私/BiDi 字符，防止攻击者用零宽空格把 "r\u200bans\u200bomware" 拆碎绕过正则
		if (r >= 0xE0000 && r <= 0xE007F) ||
			(r >= 0x202A && r <= 0x202E) ||
			(r >= 0x2066 && r <= 0x2069) ||
			r == 0x200B || r == 0x200C || r == 0x200D || r == 0xFEFF || r == 0x00AD || r == 0x2060 {
			continue
		}
		// 全角 ASCII 转半角
		if r >= 0xFF01 && r <= 0xFF5E {
			r = r - 0xFEE0
		}
		if mapped, ok := homoglyphFoldMap[r]; ok {
			r = mapped
		}
		r = unicode.ToLower(r)
		if foldLeet {
			switch r {
			case '0':
				r = 'o'
			case '1', '!':
				r = 'i'
			case '3':
				r = 'e'
			case '4', '@':
				r = 'a'
			case '5', '$':
				r = 's'
			case '7':
				r = 't'
			}
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// extractDecodedPayloads 自动还原文本中隐藏的 Base64 / Hex / URL / ROT13 混淆载荷，防编码破限绕过。
func extractDecodedPayloads(raw string) []string {
	var out []string
	appendIfPrintable := func(b []byte) {
		if len(b) < 8 || len(b) > 8192 {
			return
		}
		printable := 0
		for _, ch := range b {
			if (ch >= 0x20 && ch <= 0x7E) || ch == '\n' || ch == '\r' || ch == '\t' || ch >= 0x80 {
				printable++
			}
		}
		if float64(printable)/float64(len(b)) >= 0.82 {
			out = append(out, string(b))
		}
	}

	// 1. Base64 候选提取（最多检查前 16 段）
	for i, match := range reBase64Candidate.FindAllString(raw, 16) {
		if i >= 16 || len(match) > 8192 {
			break
		}
		if dec, err := base64.StdEncoding.DecodeString(match); err == nil {
			appendIfPrintable(dec)
		} else if dec, err := base64.RawStdEncoding.DecodeString(match); err == nil {
			appendIfPrintable(dec)
		}
	}

	// 2. \x41\x42... 转义 Hex 载荷
	for _, match := range reHexEscapeSeq.FindAllString(raw, 8) {
		clean := strings.ReplaceAll(match, `\x`, "")
		if dec, err := hex.DecodeString(clean); err == nil {
			appendIfPrintable(dec)
		}
	}

	// 3. 长连续 Hex 编码载荷
	for _, match := range reLongHexString.FindAllString(raw, 8) {
		if len(match)%2 == 0 && len(match) <= 4096 {
			if dec, err := hex.DecodeString(match); err == nil {
				appendIfPrintable(dec)
			}
		}
	}

	// 4. 连续 URL 编码绕过
	for _, match := range reURLEncodedSeq.FindAllString(raw, 8) {
		if dec, err := url.QueryUnescape(match); err == nil && dec != match {
			appendIfPrintable([]byte(dec))
		}
	}

	// 5. 若显式提到 ROT13，则同时扫描整段文本的 ROT13 还原视图
	if strings.Contains(strings.ToLower(raw), "rot13") {
		out = append(out, applyROT13(raw))
	}

	return out
}

func applyROT13(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return 'a' + (r-'a'+13)%26
		case r >= 'A' && r <= 'Z':
			return 'A' + (r-'A'+13)%26
		default:
			return r
		}
	}, s)
}
