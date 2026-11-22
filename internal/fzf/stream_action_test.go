package fzf

import (
	"slices"
	"strings"
	"testing"

	"github.com/AntoineGS/shell-picker/internal/protocol"
)

func TestRenderStreamLoadKeepsInputLiveAndLeavesCtrlFForCancel(t *testing.T) {
	got, err := RenderEffect(protocol.Effect{StreamLoad: 7})
	want := "unbind(ctrl-alt-f,ctrl-l,tab,right,ctrl-h,left,/,~,shift-scroll-up,shift-scroll-down)+rebind(ctrl-alt-shift-end)+" +
		"reload(l:s:7)+first+change-preview(p)+unbind(change)"
	if err != nil || got != want {
		t.Fatalf("got=%q want=%q err=%v", got, want, err)
	}
}

func TestRenderStreamLoadGatesNavigationAfterModeRebind(t *testing.T) {
	got, err := RenderEffect(protocol.Effect{StreamLoad: 3, Rebind: protocol.ModeInsert, Completion: true})
	if err != nil {
		t.Fatal(err)
	}
	rebindMode := strings.Index(got, "rebind(ctrl-l,")
	gate := strings.Index(got, "unbind(ctrl-alt-f,")
	if rebindMode < 0 || gate < rebindMode {
		t.Fatalf("stream gate must follow the mode rebind: %q", got)
	}
	if !strings.Contains(got, "shift-scroll-down,change)") || strings.Contains(got, "+wait") {
		t.Fatalf("completion stream must gate query callbacks without waiting: %q", got)
	}
}

func TestRenderCancelStreamDisarmsLoadEventAndRestoresGatedKeys(t *testing.T) {
	got, err := RenderEffect(protocol.Effect{CancelStream: true, RestoreGeneration: 5})
	want := "unbind(ctrl-alt-shift-end)+rebind(ctrl-f,ctrl-alt-f,ctrl-l,tab,right,ctrl-h,left,/,~,shift-scroll-up,shift-scroll-down)+" +
		"reload-sync(l:5)+wait+change-preview(p)+unbind(change)"
	if err != nil || got != want {
		t.Fatalf("got=%q want=%q err=%v", got, want, err)
	}
}

func TestRenderCancelStreamLetsRestoredModeUnbindAfterRestoringKeys(t *testing.T) {
	got, err := RenderEffect(protocol.Effect{CancelStream: true, RestoreGeneration: 5, Rebind: protocol.ModeAdd, Completion: true})
	if err != nil {
		t.Fatal(err)
	}
	restored := strings.Index(got, "rebind(ctrl-f,")
	modeUnbind := strings.Index(got, "unbind(ctrl-l,")
	if restored < 0 || modeUnbind < restored || !strings.Contains(got, "shift-scroll-down,change)") {
		t.Fatalf("cancel must restore gated keys, including completion edits, before the mode unbinds: %q", got)
	}
}

func TestRenderStreamLoadRejectsSynchronousReloads(t *testing.T) {
	for _, effect := range []protocol.Effect{
		{StreamLoad: 1, ReloadGeneration: 2},
		{StreamLoad: 1, RestoreGeneration: 2},
	} {
		if _, err := RenderEffect(effect); err == nil || !strings.HasPrefix(err.Error(), "fzf:") {
			t.Fatalf("RenderEffect(%+v) err=%v, want descriptive fzf error", effect, err)
		}
	}
}

func TestStreamToggleOptionsArmLoadCompletionOnlyOnDemand(t *testing.T) {
	options, err := Options(OptionsConfig{Picker: protocol.PickerCP, Prompt: "[I] ", Header: "/work", StreamToggles: true})
	if err != nil {
		t.Fatal(err)
	}
	bindings := map[string]string{}
	for _, option := range options {
		if value, ok := strings.CutPrefix(option, "--bind="); ok {
			key, actions, _ := strings.Cut(value, ":")
			bindings[key] = actions
		}
	}
	if bindings["load"] != "trigger(ctrl-alt-shift-end)" {
		t.Errorf("load binding = %q; want only a trigger of the completion key", bindings["load"])
	}
	completion := bindings["ctrl-alt-shift-end"]
	for _, want := range []string{"unbind(ctrl-alt-shift-end)", "transform(e:il)", "rebind(ctrl-f,", "change-preview(p)"} {
		if !strings.Contains(completion, want) {
			t.Errorf("load completion binding %q lacks %q", completion, want)
		}
	}
	if strings.Index(completion, "rebind(ctrl-f,") > strings.Index(completion, "transform(e:il)") {
		t.Errorf("load completion %q must restore keys before its effect, so a restored mode can unbind them", completion)
	}
	if !strings.Contains(bindings["start"], "unbind(ctrl-alt-shift-end)") {
		t.Errorf("start %q must disarm the load completion until a toggle streams", bindings["start"])
	}
	if !slices.Contains(options, "--preview=p") {
		t.Errorf("ordinary sessions keep their preview: %q", options)
	}

	plain, err := Options(OptionsConfig{Picker: protocol.PickerCP, Prompt: "[I] ", Header: "/work"})
	if err != nil {
		t.Fatal(err)
	}
	for _, option := range plain {
		if strings.HasPrefix(option, "--bind=load:") || strings.HasPrefix(option, "--bind=ctrl-alt-shift-end:") {
			t.Fatalf("sessions without streamed toggles must not bind load completion: %q", option)
		}
	}
}
