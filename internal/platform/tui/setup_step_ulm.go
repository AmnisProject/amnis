// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"fmt"
	"strconv"
	"strings"
)

func groupMarketplaceByCategory(items []ULMTemplate) []ULMTemplate {
	order := make([]string, 0, 8)
	byCat := make(map[string][]ULMTemplate)
	for _, it := range items {
		if _, ok := byCat[it.Category]; !ok {
			order = append(order, it.Category)
		}
		byCat[it.Category] = append(byCat[it.Category], it)
	}
	grouped := make([]ULMTemplate, 0, len(items))
	for _, cat := range order {
		grouped = append(grouped, byCat[cat]...)
	}
	return grouped
}

func (w *SetupWizard) runInteractiveULM() error {
	writeln(w.out, Section("[3/4]", "ROUTING INTELLIGENCE (ULM LISTS)"))
	writeln(w.out, Gray("  Categories routed via AmneziaWG 3.1+ (RU Bypass keeps domestic banks/gov direct):"))
	writeln(w.out)

	marketplace := groupMarketplaceByCategory(ULMMarketplace())
	lastCat := ""
	for i, t := range marketplace {
		if t.Category != lastCat {
			lastCat = t.Category
			writef(w.out, "  %s\n", BoldAmber("["+strings.ToUpper(t.Category)+"]"))
		}
		mark := Gray("[ ]")
		if w.state.SelectedULMs[t.ID] {
			mark = BoldGreen("[x]")
		}
		writef(w.out, "  %2d. %s %s %s\n", i+1, mark, Bold(PadRight(t.Name, 26)), Gray(Truncate(t.Desc, 39)))
	}
	writeln(w.out)

	for {
		line, err := w.readLine(fmt.Sprintf("  Enter=defaults · %s add/remove · %s replace · %s · %s: ",
			Cyan("+N/-N"), Cyan("1,3,5"), Cyan("all"), Cyan("none")))
		if err != nil {
			return err
		}
		if line == "" {
			break
		}
		if w.applyULMSelection(line, marketplace) {
			break
		}
		writef(w.out, "  %s Enter +N/-N, list numbers (1..%d), 'all', or 'none'.\n",
			BadgeErr("Invalid selection:"), len(marketplace))
	}

	var chosen []string
	for _, t := range marketplace {
		if w.state.SelectedULMs[t.ID] {
			chosen = append(chosen, t.Name)
		}
	}
	summary := Truncate(strings.Join(chosen, ", "), 52)
	writef(w.out, "  %s %d list(s) active (%s)\n", BadgeOK("Selected:"), len(chosen), summary)
	return nil
}

func (w *SetupWizard) applyULMSelection(input string, marketplace []ULMTemplate) bool {
	lower := strings.ToLower(strings.TrimSpace(input))
	if lower == "none" || lower == "0" || lower == "нет" {
		w.state.SelectedULMs = make(map[string]bool)
		return true
	}
	if lower == "all" || lower == "*" || lower == "все" {
		w.state.SelectedULMs = make(map[string]bool)
		for _, t := range marketplace {
			w.state.SelectedULMs[t.ID] = true
		}
		return true
	}
	fields := strings.FieldsFunc(input, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';'
	})
	if len(fields) == 0 {
		return false
	}

	deltaMode := false
	for _, f := range fields {
		if strings.HasPrefix(f, "+") || strings.HasPrefix(f, "-") {
			deltaMode = true
			break
		}
	}

	next := make(map[string]bool)
	if deltaMode {
		for k, v := range w.state.SelectedULMs {
			if v {
				next[k] = true
			}
		}
	}

	for _, f := range fields {
		f = strings.TrimSpace(f)
		remove := strings.HasPrefix(f, "-")
		numStr := strings.TrimLeft(f, "+-")
		idx, err := strconv.Atoi(numStr)
		if err != nil || idx < 1 || idx > len(marketplace) {
			return false
		}
		id := marketplace[idx-1].ID
		if remove {
			delete(next, id)
		} else {
			next[id] = true
		}
	}
	w.state.SelectedULMs = next
	return true
}
