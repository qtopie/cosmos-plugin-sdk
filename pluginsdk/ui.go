package pluginsdk

import "strings"

// SlotKind defines the universal 4-level slot topology [SPEC-UI-UNIV-001].
type SlotKind string

const (
	SlotTile   SlotKind = "tile"   // 紧凑指标/胶囊 (Small/Mini, e.g. chat dock, status bar, popup header)
	SlotInline SlotKind = "inline" // 会话流/文档流内嵌 (Embedded, e.g. generative chat card, in-page overlay)
	SlotPanel  SlotKind = "panel"  // 侧边栏/抽屉面板 (Sidebar, e.g. desktop drawer, Chrome SidePanel, VSCode ActivityBar)
	SlotFull   SlotKind = "full"   // 独立全屏/大窗口 (App/Portal, e.g. desktop window, browser tab, editor panel)
)

// CardMetric defines a key-value metric field on a declarative card.
type CardMetric struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Unit  string `json:"unit,omitempty"`
}

// CardAction defines an interactive button on a declarative card UI.
type CardAction struct {
	Label   string `json:"label"`
	Method  string `json:"method"`
	Variant string `json:"variant,omitempty"` // "primary" | "secondary" | "subtle" | "danger"
}

// CardUIHint provides declarative rendering metadata for Native Cards across all hosts [SPEC-UI-UNIV-004].
type CardUIHint struct {
	Template string       `json:"template"`          // e.g. "metric", "timer", "status", "action"
	Title    string       `json:"title,omitempty"`
	Icon     string       `json:"icon,omitempty"`    // SVG string or icon identifier
	Metrics  []CardMetric `json:"metrics,omitempty"` // Key display metrics
	Actions  []CardAction `json:"actions,omitempty"` // Interactive buttons
}

// NormalizeSlots resolves and synchronizes legacy TargetSlots and universal Slots.
// It ensures two-way compatibility between new universal hosts and existing Wails frontend bindings.
func NormalizeSlots(targetSlots []string, slots []SlotKind) ([]SlotKind, []string) {
	slotSet := make(map[SlotKind]struct{})
	targetSet := make(map[string]struct{})

	for _, s := range slots {
		if s != "" {
			slotSet[s] = struct{}{}
		}
	}
	for _, ts := range targetSlots {
		if ts != "" {
			targetSet[ts] = struct{}{}
		}
	}

	// 1. Map legacy TargetSlots -> universal Slots
	for ts := range targetSet {
		switch strings.ToLower(ts) {
		case "chat_dock":
			slotSet[SlotTile] = struct{}{}
		case "chat_inline":
			slotSet[SlotInline] = struct{}{}
		case "dashboard":
			slotSet[SlotTile] = struct{}{}
			slotSet[SlotPanel] = struct{}{}
		case "portal":
			slotSet[SlotFull] = struct{}{}
		}
	}

	// 2. Map universal Slots -> legacy TargetSlots
	for s := range slotSet {
		switch s {
		case SlotTile:
			targetSet["chat_dock"] = struct{}{}
			targetSet["dashboard"] = struct{}{}
		case SlotInline:
			targetSet["chat_inline"] = struct{}{}
		case SlotPanel:
			targetSet["dashboard"] = struct{}{}
		case SlotFull:
			targetSet["portal"] = struct{}{}
		}
	}

	resSlots := make([]SlotKind, 0, len(slotSet))
	for s := range slotSet {
		resSlots = append(resSlots, s)
	}

	resTargets := make([]string, 0, len(targetSet))
	for ts := range targetSet {
		resTargets = append(resTargets, ts)
	}

	return resSlots, resTargets
}
