package fzf

import (
	"errors"
	"fmt"
	"strings"

	"github.com/AntoineGS/shell-picker/internal/protocol"
)

type action struct{ text string }

var (
	navigationKeys      = []string{"ctrl-l", "tab", "right", "ctrl-h", "left", "/", "~"}
	listPagingKeys      = []string{"ctrl-u", "ctrl-d"}
	normalCommandKeys   = []string{"h", "j", "k", "l", "i", "a", "q", "space", "g", "G", "jump"}
	normalPagingKeys    = []string{",", "."}
	normalPrintableKeys = buildNormalPrintableKeys()
	normalKeys          = appendKeys(normalCommandKeys, normalPagingKeys, normalPrintableKeys)
)

func sequence(actions ...action) string {
	parts := make([]string, 0, len(actions))
	for _, item := range actions {
		if item.text != "" {
			parts = append(parts, item.text)
		}
	}
	return strings.Join(parts, "+")
}

func enableSearch() action  { return action{text: "enable-search"} }
func disableSearch() action { return action{text: "disable-search"} }
func clearQuery() action    { return action{text: "clear-query"} }
func clearMulti() action    { return action{text: "clear-multi"} }
func acceptEnter() action   { return action{text: "print(enter)+accept"} }
func cancel() action        { return action{text: "cancel"} }
func ignore() action        { return action{text: "ignore"} }
func wait() action          { return action{text: "wait"} }
func first() action         { return action{text: "first"} }
func last() action          { return action{text: "last"} }
func jump() action          { return action{text: "jump"} }
func down() action          { return action{text: "down"} }
func up() action            { return action{text: "up"} }
func abort() action {
	// While fzf is wait-blocked it permits cancel, but defers a direct abort.
	// Cancel first releases the wait, then abort produces exit status 130.
	return action{text: sequence(cancel(), action{text: "abort"})}
}
func toggle() action       { return action{text: "toggle"} }
func halfPageUp() action   { return action{text: "half-page-up"} }
func halfPageDown() action { return action{text: "half-page-down"} }
func previewHalfPageUp() action {
	return action{text: "preview-half-page-up"}
}
func previewHalfPageDown() action {
	return action{text: "preview-half-page-down"}
}
func reloadEmpty() action          { return action{text: "reload-sync(l:empty)"} }
func changePreviewDefault() action { return action{text: "change-preview(p)"} }
func changePreviewInvalid() action { return action{text: "change-preview(p:invalid)"} }

func rebind(mode protocol.Mode) action {
	switch mode {
	case protocol.ModeInsert:
		return keyAction("rebind", appendKeys(navigationKeys, listPagingKeys))
	case protocol.ModeNormal:
		return keyAction("rebind", appendKeys(navigationKeys, listPagingKeys, normalKeys))
	case protocol.ModeAdd:
		return action{}
	default:
		return action{}
	}
}

func unbind(mode protocol.Mode) action {
	switch mode {
	case protocol.ModeInsert:
		return keyAction("unbind", normalKeys)
	case protocol.ModeNormal:
		return action{}
	case protocol.ModeAdd:
		return keyAction("unbind", appendKeys(navigationKeys, listPagingKeys, normalKeys))
	default:
		return action{}
	}
}

func startUnbind() action {
	return keyAction("unbind", appendKeys(normalKeys, []string{"change"}))
}

func keyAction(name string, keys []string) action {
	var ordinarySize, ordinaryCount, alternateCount int
	for _, key := range keys {
		if usesAlternateActionDelimiter(key) {
			alternateCount++
			continue
		}
		ordinaryCount++
		ordinarySize += len(key) + strings.Count(key, `\`) + strings.Count(key, ",")
	}
	size := len(name) + 2 + ordinarySize + max(0, ordinaryCount-1)
	if alternateCount != 0 {
		size += len(name) + 2 + alternateCount + max(0, alternateCount-1)
		if ordinaryCount != 0 {
			size++
		}
	}
	var text strings.Builder
	text.Grow(size)
	if ordinaryCount != 0 || alternateCount == 0 {
		text.WriteString(name)
		text.WriteByte('(')
		var written int
		for _, key := range keys {
			if usesAlternateActionDelimiter(key) {
				continue
			}
			if written != 0 {
				text.WriteByte(',')
			}
			writeActionKey(&text, key)
			written++
		}
		text.WriteByte(')')
	}
	if alternateCount != 0 {
		if ordinaryCount != 0 {
			text.WriteByte('+')
		}
		text.WriteString(name)
		text.WriteByte('[')
		var written int
		for _, key := range keys {
			if !usesAlternateActionDelimiter(key) {
				continue
			}
			if written != 0 {
				text.WriteByte(',')
			}
			text.WriteString(key)
			written++
		}
		text.WriteByte(']')
	}
	return action{text: text.String()}
}

func usesAlternateActionDelimiter(key string) bool {
	return key == `\` || key == "(" || key == ")"
}

func encodeActionKey(key string) string {
	var encoded strings.Builder
	encoded.Grow(len(key) + strings.Count(key, `\`) + strings.Count(key, ","))
	writeActionKey(&encoded, key)
	return encoded.String()
}

func writeActionKey(encoded *strings.Builder, key string) {
	for index := range len(key) {
		if key[index] == '\\' || key[index] == ',' {
			encoded.WriteByte('\\')
		}
		encoded.WriteByte(key[index])
	}
}

func appendKeys(groups ...[]string) []string {
	var size int
	for _, group := range groups {
		size += len(group)
	}
	result := make([]string, 0, size)
	for _, group := range groups {
		result = append(result, group...)
	}
	return result
}

func reload(generation uint64) action {
	return action{text: fmt.Sprintf("reload-sync(l:%d)", generation)}
}

func reloadForEvent(generation, eventID uint64) action {
	if eventID == 0 {
		return reload(generation)
	}
	return action{text: fmt.Sprintf("reload-sync(l:%d:%d)", generation, eventID)}
}

func changeModePrompt(prompt string) (action, error) {
	switch prompt {
	case "[I] ", "[N] ", "[A] ", "[A!] ":
		return action{text: "change-prompt(" + prompt + ")"}, nil
	default:
		return action{}, errors.New("fzf: invalid mode prompt")
	}
}

func put(text string) (action, error) {
	if text != "/" && text != "~" {
		return action{}, errors.New("fzf: put accepts only slash or tilde")
	}
	return action{text: "put(" + text + ")"}, nil
}

func validateActionArgument(argument string) error {
	if strings.ContainsAny(argument, "\r\n\x00") {
		return errors.New("fzf: action argument contains a control delimiter")
	}
	return nil
}

func transformEvent(opcode protocol.Opcode) action {
	return action{text: "transform(e:" + string(opcode) + ")"}
}

func trigger(key string) action { return action{text: "trigger(" + key + ")"} }

func binding(keys string, actions ...action) string {
	return "--bind=" + keys + ":" + sequence(actions...)
}

func RenderEffect(effect protocol.Effect) (string, error) {
	return renderEffect(effect, 0)
}

func RenderEffectForEvent(effect protocol.Effect, eventID uint64) (string, error) {
	return renderEffect(effect, eventID)
}

func renderEffect(effect protocol.Effect, eventID uint64) (string, error) {
	if effect.InvalidPath && effect.Put != "/" {
		return "", errors.New("fzf: invalid path effect requires put slash")
	}
	if effect.ReloadGeneration != 0 && effect.RestoreGeneration != 0 {
		return "", errors.New("fzf: reload and restore generations are mutually exclusive")
	}
	if effect.StreamLoad != 0 && (effect.ReloadGeneration != 0 || effect.RestoreGeneration != 0) {
		return "", errors.New("fzf: a streamed load excludes synchronous reloads")
	}
	actions := make([]action, 0, 12)
	actions = append(actions, cancelStreamActions(effect)...)
	switch effect.Search {
	case "":
	case "on":
		actions = append(actions, enableSearch())
	case "off":
		actions = append(actions, disableSearch())
	default:
		return "", fmt.Errorf("fzf: invalid search state %q", effect.Search)
	}
	if effect.Rebind != "" {
		if effect.Rebind != protocol.ModeInsert && effect.Rebind != protocol.ModeNormal && effect.Rebind != protocol.ModeAdd {
			return "", fmt.Errorf("fzf: invalid rebind mode %q", effect.Rebind)
		}
		actions = append(actions, rebind(effect.Rebind), unbind(effect.Rebind))
	}
	if effect.ClearMulti {
		actions = append(actions, clearMulti())
	}
	if effect.SelectionLimit != 0 {
		if effect.SelectionLimit != 1 && effect.SelectionLimit != 4096 {
			return "", errors.New("fzf: invalid selection limit")
		}
		actions = append(actions, action{text: fmt.Sprintf("change-multi(%d)", effect.SelectionLimit)})
	}
	if effect.ToggleSelection {
		actions = append(actions, toggle())
	}
	if effect.ReloadGeneration != 0 {
		actions = append(actions, reloadForEvent(effect.ReloadGeneration, eventID))
	}
	if effect.RestoreGeneration != 0 {
		actions = append(actions, reloadForEvent(effect.RestoreGeneration, eventID))
	}
	actions = append(actions, streamLoadActions(effect)...)
	if effect.ClearQuery {
		actions = append(actions, clearQuery())
	}
	if effect.Put != "" {
		putAction, err := put(effect.Put)
		if err != nil {
			return "", err
		}
		actions = append(actions, putAction)
	}
	if effect.InvalidPath {
		// Arm restore only after this empty reload finishes. A result-final
		// binding can fire for an older search and be consumed too early.
		actions = append(actions, reloadEmpty(), wait(), changePreviewInvalid(), keyAction("rebind", []string{"change"}))
	}
	if effect.Abort {
		actions = append(actions, abort())
	}
	if effect.Accept {
		if effect.Insert {
			actions = append(actions, action{text: "print(insert)+accept"})
		} else {
			actions = append(actions, acceptEnter())
		}
	}
	if effect.Ignore {
		actions = append(actions, ignore())
	}
	if effect.ReloadGeneration != 0 || effect.RestoreGeneration != 0 {
		// A following query edit can overwrite fzf's queued reload request.
		// Both reload paths must finish before accepting more input, or a
		// coordinator reservation can remain held without a load callback.
		actions = append(actions, wait())
	}
	if effect.ReloadGeneration != 0 || effect.StreamLoad != 0 {
		actions = append(actions, first())
	}
	if effect.ReloadGeneration != 0 || effect.RestoreGeneration != 0 || effect.StreamLoad != 0 {
		actions = append(actions, changePreviewDefault())
		if !effect.Completion {
			actions = append(actions, keyAction("unbind", []string{"change"}))
		}
	}
	if effect.Prompt != "" {
		prompt, err := changeModePrompt(effect.Prompt)
		if err != nil {
			return "", err
		}
		actions = append(actions, prompt)
	}
	if effect.Header != "" {
		header, err := effectHeaderAction(effect)
		if err != nil {
			return "", err
		}
		actions = append(actions, header)
	}
	restoreActions, err := queryRestoreActions(effect)
	if err != nil {
		return "", err
	}
	actions = append(actions, restoreActions...)
	if effect.SetSearchQuery {
		actions = append(actions, literalTransform("search", effect.SearchQuery))
	}
	return sequence(actions...), nil
}
