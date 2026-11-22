package fzf

import (
	"fmt"

	"github.com/AntoineGS/shell-picker/internal/protocol"
)

// loadCompletionKey holds the load completion callback. fzf collects the
// actions of events queued together before running any of them, so start
// cannot reliably disarm a load binding that fires with the initial input.
// The load event therefore only triggers this key, whose binding is looked up
// when the trigger runs: it is armed only while a load is awaited.
const loadCompletionKey = "ctrl-alt-shift-end"

var (
	// Keys whose callbacks need a complete candidate list. A streamed source
	// switch leaves Ctrl-F bound so it can cancel back to the browser.
	inputLoadingKeys = []string{"ctrl-f", "ctrl-alt-f", "ctrl-l", "tab", "right", "ctrl-h", "left", "/", "~",
		"shift-scroll-up", "shift-scroll-down"}
	streamLoadingKeys = inputLoadingKeys[1:]
)

// restoreLoadingKeys rebinds every key gated while a list loads. It precedes
// the mode rebind or unbind of the same action list, so a restored mode such
// as Add can still disable navigation keys afterwards.
func restoreLoadingKeys(completion bool) action {
	restored := appendKeys(inputLoadingKeys)
	if completion {
		restored = append(restored, "change")
	}
	return keyAction("rebind", restored)
}

func loadCompletionBindings(completion bool) []string {
	return []string{
		binding(loadCompletionKey, keyAction("unbind", []string{loadCompletionKey}), restoreLoadingKeys(completion),
			transformEvent(protocol.OpInputLoaded), changePreviewDefault()),
		binding("load", trigger(loadCompletionKey)),
	}
}

// streamReload replaces the list asynchronously so typing and cursor movement
// stay live while the candidates arrive.
func streamReload(stream uint64) action {
	return action{text: fmt.Sprintf("reload(l:s:%d)", stream)}
}

// streamLoadActions gates list-dependent keys and arms the load completion,
// which rebinds them once the streamed list is complete.
func streamLoadActions(effect protocol.Effect) []action {
	if effect.StreamLoad == 0 {
		return nil
	}
	gated := streamLoadingKeys
	if effect.Completion {
		gated = appendKeys(streamLoadingKeys, []string{"change"})
	}
	return []action{keyAction("unbind", gated), keyAction("rebind", []string{loadCompletionKey}),
		streamReload(effect.StreamLoad)}
}

// cancelStreamActions disarms the load completion so the restore reload that
// follows does not report a streamed load completion, and restores the keys
// the stream gated.
func cancelStreamActions(effect protocol.Effect) []action {
	if !effect.CancelStream {
		return nil
	}
	return []action{keyAction("unbind", []string{loadCompletionKey}), restoreLoadingKeys(effect.Completion)}
}
