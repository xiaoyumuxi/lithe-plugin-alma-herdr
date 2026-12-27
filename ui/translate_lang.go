package ui

import (
	"regexp"
	"strings"
	"unicode"
)

// What language a block is in, and whether it is worth asking translation for. Code, commands,
// URLs, paths and identifiers are left out before counting letters; Latin prose is English unless
// Spanish, French or German function words outnumber English ones.

const langNone = "none"

var (
	translationCommandRe   = regexp.MustCompile(`^\$?\s*(?:sudo\s+)?(?:pnpm|npm|npx|yarn|bun|bunx|git|go|cargo|rustc|make|cd|ls|cat|rm|mv|cp|mkdir|curl|wget|python3?|pip3?|node|deno|brew|docker|kubectl|ssh|scp|xcodebuild|xcrun|swift|gradle|\./gradlew|\./\S+)\s`)
	translationSentenceRe  = regexp.MustCompile(`[.!?](?:\s|$)|[。！？]`)
	translationErrorLineRe = regexp.MustCompile(`^(?:[A-Z]\w*(?:Error|Exception)|Error|panic|fatal|FATAL|ERROR|WARN(?:ING)?|Traceback|E\d{3,}|npm ERR!)(?::|\s\(|\s*$)`)
	translationItemMarkRe  = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)
	translationLatinWordRe = regexp.MustCompile(`\p{Latin}{2,}|\bi\b|\ba\b`)
	translationGermanRe    = regexp.MustCompile(`(?i)[äöüß]`)
	translationProseStrips = []*regexp.Regexp{
		regexp.MustCompile("(?s)```.*?(?:```|$)"),
		regexp.MustCompile("`[^`\\n]*`?"),
		regexp.MustCompile(`<[^>\n]+>`),
		regexp.MustCompile(`\]\([^)\s]*\)`),
		regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`),
		regexp.MustCompile(`(?i)\bwww\.\S+`),
		regexp.MustCompile(`\S+@\S+\.\w+`),
		regexp.MustCompile(`(?:~|\.{1,2})?/?(?:[\w.@-]+/)+[\w.@-]*`),
		regexp.MustCompile(`(?i)\b[\w-]+\.(?:ts|tsx|js|mjs|jsx|go|swift|kt|kts|py|rs|json|ya?ml|toml|md|sh|css|html|sql|txt|log|lock|plist|xml|gradle)\b`),
		regexp.MustCompile(`\b[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)+(?:\(\))?`),
		regexp.MustCompile(`\b[A-Za-z_$][\w$]*\(\)`),
		regexp.MustCompile(`\b\w*_\w+\b`),
		regexp.MustCompile(`\b[a-z]+[A-Z][A-Za-z0-9]*\b`),
		regexp.MustCompile(`\b[A-Z][a-z0-9]+(?:[A-Z]+[a-z0-9]*)+\b`),
		regexp.MustCompile(`(?:^|\s)--?[\w-]+`),
		regexp.MustCompile(`\bv?\d+(?:\.\d+)+\b`),
		regexp.MustCompile(`(?m)^\s*(?:#{1,6}|>+|[-*+]|\d+[.)])\s+`),
		regexp.MustCompile(`[*_~|]`),
	}
)

// zhPairs are Simplified and Traditional pairs of common characters that differ.
const zhPairs = "这這个個们們说說时時为為会會来來对對发發后後过過还還问問题題应應该該实實现現点點开開关關经經样樣么麼进進种種动動让讓没沒从從两兩话話认認东東长長车車门門马馬书書见見专專业業务務网網络絡页頁设設计計机機电電脑腦请請输輸选選择擇项項错錯误誤显顯执執码碼线線将將层層数數据據库庫测測试試档檔处處运運环環变變载載写寫读讀删刪复複制製盘盤储儲连連断斷缓緩图圖标標签簽帮幫难難简簡体體万萬与與产產级級节節结結构構组組里裡闪閃烁爍广廣爱愛无無听聽观觀华華国國学學气氣汉漢语語记記备備统統调調报報战戰钟鐘旧舊买買卖賣钱錢银銀闭閉间間闻聞际際视視览覽历歷压壓达達远遠适適递遞边邊链鏈键鍵锁鎖频頻颜顏风風飞飛验驗区區单單头頭导導尽盡属屬币幣师師带帶废廢张張归歸当當录錄态態总總扩擴扫掃护護换換损損权權杂雜条條极極检檢欢歡毕畢汇匯浏瀏灵靈热熱状狀独獨画畫监監础礎确確离離积積称稱稳穩类類紧緊红紅纪紀约約纯純纸紙练練细細终終绑綁给給绝絕继繼续續维維编編缩縮职職联聯胜勝艺藝获獲营營虑慮虽雖补補装裝规規觉覺订訂训訓议議讲講许許论論访訪证證评評识識词詞译譯详詳课課谁誰谈談谢謝负負质質购購费費资資转轉轮輪软軟轻輕较較辑輯违違释釋钮鈕销銷阅閱队隊阶階险險随隨隐隱静靜顶頂顺順须須预預领領馈饋驱驅"

var (
	zhHansSet, zhHantSet = func() (map[rune]bool, map[rune]bool) {
		hans, hant := map[rune]bool{}, map[rune]bool{}
		runes := []rune(zhPairs)
		for i := 0; i+1 < len(runes); i += 2 {
			hans[runes[i]] = true
			hant[runes[i+1]] = true
		}
		return hans, hant
	}()
	translationStopwords = map[string]map[string]bool{
		"en": translationWordSet("the a an and or of to in is are was were be it this that for with on as at by from not but if you we i can will so do does have has"),
		"es": translationWordSet("el la los las y o de del que en es son un una por para con no se lo su al como más pero"),
		"fr": translationWordSet("le la les et ou de des du que en est sont un une pour avec ne pas se ce qui dans au aux sur mais"),
		"de": translationWordSet("der die das und oder zu ist sind ein eine nicht mit von den dem des auf für auch sich es im aber wenn"),
	}
	translationLatinLangs = []string{"en", "es", "fr", "de"}
)

func translationWordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

// translationProse removes what is never translated: code, URLs, paths, identifiers, markdown.
func translationProse(block string) string {
	for _, re := range translationProseStrips {
		block = re.ReplaceAllLiteralString(block, " ")
	}
	return block
}

// translationLang detects the language of a block, or langNone when there is nothing to translate.
func translationLang(block string) string {
	text := strings.TrimSpace(block)
	if text == "" || strings.HasPrefix(text, "```") {
		return langNone
	}
	first := translationItemMarkRe.ReplaceAllLiteralString(strings.SplitN(text, "\n", 2)[0], "")
	if !strings.Contains(text, "\n") && (translationCommandRe.MatchString(first) && !translationSentenceRe.MatchString(translationProse(first)) || translationErrorLineRe.MatchString(first)) {
		return langNone
	}
	allErrors := true
	for _, line := range strings.Split(text, "\n") {
		if !translationErrorLineRe.MatchString(strings.TrimSpace(line)) {
			allErrors = false
			break
		}
	}
	if allErrors {
		return langNone
	}
	prose := translationProse(text)
	var han, kana, hangul, latin, hans, hant int
	for _, ch := range prose {
		switch {
		case unicode.Is(unicode.Han, ch):
			han++
			if zhHansSet[ch] {
				hans++
			} else if zhHantSet[ch] {
				hant++
			}
		case (unicode.Is(unicode.Hiragana, ch) || unicode.Is(unicode.Katakana, ch)) && ch != 'ー' && ch != '・':
			kana++
		case unicode.Is(unicode.Hangul, ch):
			hangul++
		case unicode.Is(unicode.Latin, ch):
			latin++
		}
	}
	cjk := han + kana + hangul
	words := translationLatinWordRe.FindAllString(strings.ToLower(prose), -1)
	if cjk == 0 && len(words) == 0 {
		return langNone
	}
	if cjk > 0 && float64(cjk)/(float64(cjk)+float64(latin)/3) >= .5 {
		switch {
		case float64(hangul) >= float64(cjk)/2:
			return "ko"
		case kana >= 2 && float64(kana) >= float64(han+kana)*.1:
			return "ja"
		case hans > hant:
			return "zh-Hans"
		case hant > hans:
			return "zh-Hant"
		case kana > 0:
			return "ja"
		}
		return "zh"
	}
	score := map[string]int{}
	for _, word := range words {
		for _, lang := range translationLatinLangs {
			if translationStopwords[lang][word] {
				score[lang]++
			}
		}
	}
	best := "en"
	for _, lang := range translationLatinLangs[1:] {
		if score[lang] > score[best] {
			best = lang
		}
	}
	if translationGermanRe.MatchString(prose) && best != "de" && score["de"] >= score[best]-1 {
		best = "de"
	}
	return best
}

// translationSameFamily reports whether two language codes name the same language for
// translation; both Chinese scripts count as one.
func translationSameFamily(a, b string) bool {
	return a == b || strings.HasPrefix(a, "zh") && strings.HasPrefix(b, "zh")
}

// translationShouldAsk reports whether a block needs translation into target.
func translationShouldAsk(block, target string) bool {
	lang := translationLang(block)
	if lang == langNone {
		return false
	}
	if lang == "zh" {
		lang = "zh-Hans"
	}
	return !translationSameFamily(lang, target)
}
