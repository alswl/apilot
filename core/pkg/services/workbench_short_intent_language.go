package services

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	englishObject = `(?:this task|the task|the selected task|the current task|task|it)`
	englishPlease = `(?:(?:please|(?:can|could|would) you(?: please)?) )?`
	chineseObject = `(?:这个任务|这项任务|这条任务|该任务|此任务|当前任务|选中的任务|任务|它)`
	chinesePlease = `(?:请帮我|麻烦帮我|请|帮我|麻烦)?`
)

var (
	englishComplete = regexp.MustCompile(`^` + englishPlease + `(?:` +
		`(?:complete|finish)(?: ` + englishObject + `)?|` +
		`(?:mark|set) ` + englishObject + ` (?:(?:as|to) )?(?:done|complete|completed|finished)` +
		`)(?: please)?$`)
	englishReopen = regexp.MustCompile(`^` + englishPlease + `(?:` +
		`re-?open(?: ` + englishObject + `)?|` +
		`(?:mark|set) ` + englishObject + ` (?:(?:as|to|back to) )?open` +
		`)(?: please)?$`)
	chineseComplete = regexp.MustCompile(`^` + chinesePlease + `(?:` +
		`完成` + chineseObject + `?|` +
		`(?:把|将)?` + chineseObject + `(?:标记为|标为|设为|设置为|改为)(?:已)?完成` +
		`)(?:一下|吧)?$`)
	chineseReopen = regexp.MustCompile(`^` + chinesePlease + `(?:` +
		`(?:重开|重新打开|重新开启)` + chineseObject + `?|` +
		`(?:把|将)` + chineseObject + `(?:重开|重新打开|重新开启|(?:标记为|设为|改为)未完成)` +
		`)(?:一下|吧)?$`)
)

// Resolve only whole, self-contained requests against the limited action
// grammar. No fragment of the original input is copied into a Provider prompt.
func workbenchIntentState(sentence string) string {
	sentence = strings.TrimSpace(sentence)
	if sentence == "" || len(sentence) > 160 || strings.ContainsFunc(sentence, unicode.IsControl) {
		return ""
	}
	text := strings.ToLower(strings.Join(strings.Fields(sentence), " "))
	last, size := utf8.DecodeLastRuneInString(text)
	if strings.ContainsRune(".!?。！？", last) {
		text = strings.TrimSpace(text[:len(text)-size])
	}
	if (last == '?' || last == '？' || strings.HasSuffix(text, "吗")) && !workbenchIntentRequestQuestion(text) {
		return ""
	}
	text = strings.TrimSuffix(text, "吗")
	switch {
	case text == "the work is finished; update this task",
		englishComplete.MatchString(text), chineseComplete.MatchString(text):
		return "done"
	case text == "there is still work left; update this task",
		englishReopen.MatchString(text), chineseReopen.MatchString(text):
		return "open"
	default:
		return ""
	}
}

func workbenchIntentRequestQuestion(text string) bool {
	for _, request := range []string{"please ", "can you ", "could you ", "would you ", "请", "麻烦", "帮我"} {
		if strings.HasPrefix(text, request) {
			return true
		}
	}
	return false
}

func workbenchCanonicalIntent(state string) string {
	switch state {
	case "done":
		return "Please mark the selected task as finished."
	case "open":
		return "Please put the selected task back into active work."
	default:
		return ""
	}
}
