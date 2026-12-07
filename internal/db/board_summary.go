package db

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type BoardDecisionFeedback struct {
	Item                                *HeraBoardItem
	Action, ChoiceLabel, Note, ActionID string
	Annotations                         []HeraBoardAnnotation
}

// BoardDecisionChoiceLabel applies the authored option labels to a response.
func BoardDecisionChoiceLabel(i *HeraBoardItem, choice, note string) string {
	label := ""
	if choice == "other" && strings.TrimSpace(note) != "" {
		label = "Something else"
	}
	if i.Structured != nil {
		for _, o := range i.Structured.Options {
			if choice == o.ID {
				label = o.Label
				if choice == i.Structured.Recommended {
					label += " (the recommendation)"
				}
			}
		}
	}
	return label
}

// RenderBoardDecisionSummary formats committed decision feedback.
func RenderBoardDecisionSummary(roleID int64, feedback []BoardDecisionFeedback, open, openFYIs []string) (string, string, error) {
	feedback = append([]BoardDecisionFeedback(nil), feedback...)
	sort.SliceStable(feedback, func(i, j int) bool { return feedback[i].Item.ID < feedback[j].Item.ID })
	sections := make([]string, len(feedback))
	commentCount := 0
	for n, response := range feedback {
		i := response.Item
		if response.Action == "comment" {
			commentCount++
			sections[n] = fmt.Sprintf("#%d %s\n  State: open; comment only\n  Note: ", i.ID, i.Subject)
		} else {
			sections[n] = fmt.Sprintf("#%d %s\n  Choice: %s\n  Note: ", i.ID, i.Subject, response.ChoiceLabel)
		}
	}
	var e error
	tldr := fmt.Sprintf("Aaron answered %d board decisions", len(feedback)-commentCount)
	if commentCount > 0 {
		tldr += fmt.Sprintf("; commented on %d open decisions", commentCount)
	}
	head := tldr + ". Act on these; each is already resolved.\n\n"
	if commentCount > 0 {
		head = tldr + ". Act on answers and address every annotation; comment-only decisions remain open.\n\n"
	}
	tail := "\n\nStill open: " + strings.Join(open, ", ") + "\nStill open FYIs: " + strings.Join(openFYIs, ", ")
	budget := (64*1024 - len(head) - len(tail) - len(strings.Join(sections, "\n\n"))) / len(sections)
	for n := range sections {
		note := feedback[n].Note
		if note == "" {
			note = "none"
		}
		if len(feedback[n].Annotations) > 0 {
			note, e = boardFeedback(note, feedback[n].Annotations, budget, roleID, feedback[n].ActionID)
			if e != nil {
				return "", "", e
			}
			sections[n] += note
			continue
		}
		if len(note) > budget {
			marker := fmt.Sprintf("… [truncated — full note on board item #%d; hera_board_list include_resolved=true]", feedback[n].Item.ID)
			if feedback[n].ActionID != "" {
				marker = fmt.Sprintf("… [truncated — full feedback: authenticated GET /api/hera/roles/%d/board/fyi-actions/%s]", roleID, feedback[n].ActionID)
			}
			limit := budget - len(marker)
			if limit < 0 {
				return "", "", fmt.Errorf("%w: summary: no room for a shortened note on item %d", ErrHeraBoardInvalid, feedback[n].Item.ID)
			}
			for limit > 0 && !utf8.ValidString(note[:limit]) {
				limit--
			}
			note = note[:limit] + marker
		}
		sections[n] += note
	}
	return head + strings.Join(sections, "\n\n") + tail, tldr, nil
}

func RenderBoardDroppedDecision(i *HeraBoardItem, note string) (string, string) {
	body := fmt.Sprintf("Aaron dropped board decision #%d: %s. Do not act on a stale assumption. Follow up on the board if needed.", i.ID, i.Subject)
	if note != "" {
		body += "\n\n" + note
	}
	return body, fmt.Sprintf("Aaron dropped board decision #%d", i.ID)
}
