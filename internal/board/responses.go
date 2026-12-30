package board

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

const legacyAnswerPrefix = "argus-unkeyed-answer-"

func resolvedBy(wire client.Item) string {
	switch wire.ResolvedByRole {
	case client.Administrator, client.Integration, client.Agent:
		return "agent"
	case client.Human:
		return "human"
	}
	if wire.ResolvedBy == "agent" || wire.ResolvedBy == "human" || wire.ResolvedBy == "task_archive" || wire.ResolvedBy == "argus" {
		return wire.ResolvedBy
	}
	if wire.UpdatedByPrincipal == administrator {
		return "agent"
	}
	return "human"
}

func annotationsFromTakk(in []client.Annotation) []db.HeraBoardAnnotation {
	var out []db.HeraBoardAnnotation
	for _, a := range in {
		out = append(out, db.HeraBoardAnnotation(a))
	}
	return out
}

func annotationsToTakk(in []db.HeraBoardAnnotation) []client.Annotation {
	var out []client.Annotation
	for _, a := range in {
		a.Quote, a.QuoteTruncated = "", false
		out = append(out, client.Annotation(a))
	}
	return out
}

func annotationOutcomes(in []client.AnnotationOutcome) []db.HeraBoardAnnotationOutcome {
	var out []db.HeraBoardAnnotationOutcome
	for _, a := range in {
		out = append(out, db.HeraBoardAnnotationOutcome(a))
	}
	return out
}

func (s *takkStore) HeraBoardFYIReceipt(roleID int64, actionID string) (*db.HeraBoardFYIActionReceipt, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	b, err := s.roleBoard(ctx, roleID, false)
	if err != nil {
		return nil, err
	}
	if b.ID == 0 {
		return nil, db.ErrHeraBoardNotFound
	}
	r, err := s.client.GetReceipt(ctx, b.ID, actionID, s.humanID)
	if err != nil {
		return nil, itemError("get feedback receipt", err)
	}
	return projectReceipt(roleID, b.ID, r)
}

func projectReceipt(roleID, boardID int64, r client.Receipt) (*db.HeraBoardFYIActionReceipt, error) {
	i, err := projectItem(roleID, r.Item)
	if err != nil {
		return nil, err
	}
	expected := r.OriginalUpdatedAt
	if expected.IsZero() && r.Action == "comment" {
		// Earlier receipts only have the immutable item snapshot.
		expected = r.Item.UpdatedAt
	}
	a := db.HeraBoardFYIAction{
		ActionID: r.ActionID, ItemID: i.ID, ExpectedUpdatedAt: expected, Action: r.Action,
		Note: r.Note, Choice: r.Choice, Annotations: annotationsFromTakk(r.Annotations),
	}
	return &db.HeraBoardFYIActionReceipt{
		HeraBoardFYIAction: a, RoleID: roleID, Outcome: r.Result, Item: i, CreatedAt: r.At,
		Fingerprint: feedbackFingerprint(a, i.Kind == "decision"), AnnotationOutcomes: annotationOutcomes(r.AnnotationOutcomes),
		Attachments: replyAttachments(boardID, r),
	}, nil
}

func feedbackFingerprint(a db.HeraBoardFYIAction, decision bool) string {
	a.Annotations = annotationsFromTakk(annotationsToTakk(a.Annotations))
	a.ExpectedUpdatedAt = a.ExpectedUpdatedAt.UTC()
	var payload any = a
	if decision {
		payload = db.HeraBoardAnswer{
			ActionID: a.ActionID, Action: a.Action, Annotations: a.Annotations,
			ItemID: a.ItemID, ExpectedUpdatedAt: a.ExpectedUpdatedAt, Choice: a.Choice, Note: a.Note,
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(jsonValue(payload)))
}

func (s *takkStore) AnswerHeraBoardItems(roleID int64, answers []db.HeraBoardAnswer) ([]db.HeraBoardAnswerResult, error) {
	if len(answers) == 0 || len(answers) > 16 {
		return nil, fmt.Errorf("%w: answers: need 1 to 16, got %d", db.ErrHeraBoardInvalid, len(answers))
	}
	answers = slices.Clone(answers)
	slices.SortStableFunc(answers, func(a, b db.HeraBoardAnswer) int {
		return cmp.Compare(a.ItemID, b.ItemID)
	})
	actions := make([]db.HeraBoardFYIAction, len(answers))
	durable := make([]bool, len(answers))
	for n, a := range answers {
		durable[n] = a.ActionID != "" || a.Action == "comment" || len(a.Annotations) > 0
		if a.Action == "" {
			a.Action = "answer"
		}
		actions[n] = db.HeraBoardFYIAction{
			ActionID: a.ActionID, ItemID: a.ItemID, ExpectedUpdatedAt: a.ExpectedUpdatedAt,
			Action: a.Action, Choice: a.Choice, Note: a.Note, Annotations: a.Annotations,
		}
	}
	results, err := s.humanBatch(roleID, actions, true, durable)
	if err != nil {
		return nil, err
	}
	out := make([]db.HeraBoardAnswerResult, len(results))
	for n, r := range results {
		if r.Outcome == "resolved" && !durable[n] {
			r.Item = nil
		}
		out[n] = db.HeraBoardAnswerResult(r)
	}
	return out, nil
}

func (s *takkStore) FYIHeraBoardItems(roleID int64, actions []db.HeraBoardFYIAction) ([]db.HeraBoardFYIResult, error) {
	if err := db.CheckFYIEnvelope(actions); err != nil {
		return nil, err
	}
	durable := make([]bool, len(actions))
	for n := range durable {
		durable[n] = true
	}
	return s.humanBatch(roleID, actions, false, durable)
}

func (s *takkStore) humanBatch(roleID int64, actions []db.HeraBoardFYIAction, decision bool, durable []bool) ([]db.HeraBoardFYIResult, error) {
	if err := s.guardActiveHumanBoard(roleID); err != nil {
		return nil, err
	}
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	b, err := s.roleBoard(ctx, roleID, false)
	if err != nil {
		return nil, err
	}
	out := make([]db.HeraBoardFYIResult, len(actions))
	var submit []client.Response
	var indexes []int
	for n, a := range actions {
		result, request, err := s.prepareResponse(ctx, roleID, a, decision, durable[n])
		if err != nil {
			return nil, err
		}
		out[n] = result
		if request != nil {
			submit = append(submit, *request)
			indexes = append(indexes, n)
		}
	}
	if len(submit) == 0 {
		return out, nil
	}
	result, err := s.client.RespondAsHuman(ctx, b.ID, s.humanID, submit)
	if err != nil {
		return nil, itemError("submit feedback", err)
	}
	if len(result.Results) != len(submit) {
		return nil, unavailable("submit feedback", errors.New("response count mismatch"))
	}
	var changes []boardChange
	for n, wire := range result.Results {
		r := &out[indexes[n]]
		r.Outcome, r.AnnotationOutcomes = wire.Outcome, annotationOutcomes(wire.AnnotationOutcomes)
		switch {
		case wire.Receipt != nil:
			r.Item, err = projectItem(roleID, wire.Receipt.Item)
		case wire.Item != nil:
			r.Item, err = projectItem(roleID, *wire.Item)
		}
		if err != nil {
			return nil, err
		}
		if r.Outcome == "closed" {
			r.Outcome = "invalid"
			if r.Item != nil && isAlreadyResolved(r.Item, actions[indexes[n]], decision, durable[indexes[n]]) {
				r.Outcome, r.Item = "already_resolved", nil
			}
		}
		if r.Outcome == "conflict" && wire.Item == nil {
			// A conflicting receipt fingerprint is an invalid action-ID reuse.
			// Item revision conflicts always include the current item.
			r.Outcome = "invalid"
		}
		if wire.Receipt != nil && (r.Outcome == "resolved" || r.Outcome == "started" || r.Outcome == "sent_back") && s.claimResponseEvent(b.ID, wire.ActionID) {
			switch r.Outcome {
			case "resolved":
				changes = append(changes, boardChange{r.ItemID, "resolved"})
			case "started", "sent_back":
				changes = append(changes, boardChange{r.ItemID, "updated"})
			}
		}
		uxlog.Log("[board] Takk response role=%d item=%d action=%s outcome=%s", roleID, r.ItemID, r.ActionID, r.Outcome)
	}
	s.emitChanges(ctx, roleID, changes...)
	return out, nil
}

func (s *takkStore) prepareResponse(ctx context.Context, roleID int64, a db.HeraBoardFYIAction, decision, durable bool) (db.HeraBoardFYIResult, *client.Response, error) {
	r := db.HeraBoardFYIResult{ActionID: a.ActionID, ItemID: a.ItemID, Outcome: "invalid"}
	if durable {
		if !db.ValidBoardActionID(a.ActionID) {
			return r, nil, nil
		}
		previous, err := s.HeraBoardFYIReceipt(roleID, a.ActionID)
		if err == nil {
			if previous.Fingerprint == feedbackFingerprint(a, decision) {
				r.Outcome, r.Item, r.AnnotationOutcomes = previous.Outcome, previous.Item, previous.AnnotationOutcomes
			}
			return r, nil, nil
		}
		if !errors.Is(err, db.ErrHeraBoardNotFound) {
			return r, nil, err
		}
	}
	wire, err := s.item(ctx, roleID, a.ItemID)
	if errors.Is(err, db.ErrHeraBoardNotFound) {
		r.Outcome = "not_found"
		return r, nil, nil
	}
	if err != nil {
		return r, nil, err
	}
	i, err := s.projectOwnedItem(roleID, wire)
	if err != nil {
		return r, nil, err
	}
	if decision && i.Kind != "decision" || !decision && i.Kind != "fyi" && i.Kind != "todo" && i.Kind != "action" {
		r.Outcome = "not_found"
		return r, nil, nil
	}
	if i.ResidentApproval {
		return r, nil, nil
	}
	if decision && i.Resolved {
		if !durable {
			r.Outcome = "already_resolved"
		} else {
			r.Item = i
		}
		return r, nil, nil
	}
	if a.ExpectedUpdatedAt.IsZero() || len(a.Note) > 4096 || !utf8.ValidString(a.Note) ||
		decision && a.Action != "comment" && a.Action != "answer" || !decision && !validFeedback(i, a) {
		return r, nil, nil
	}
	if i.Resolved {
		if isAlreadyResolved(i, a, false, durable) {
			r.Outcome = "already_resolved"
		} else {
			r.Item = i
		}
		return r, nil, nil
	}
	if !i.UpdatedAt.Equal(a.ExpectedUpdatedAt) {
		r.Outcome, r.Item = "conflict", i
		return r, nil, nil
	}
	if i.StartedAt != nil && a.Action != "comment" {
		r.Item = i
		return r, nil, nil
	}
	if decision && !validFeedback(i, a) {
		return r, nil, nil
	}
	if !durable {
		a.ActionID = legacyAnswerPrefix + rand.Text()
	}
	return r, &client.Response{ActionID: a.ActionID, ItemID: i.ID, ExpectedRevision: wire.Revision,
		Action: a.Action, Choice: a.Choice, Note: a.Note, Annotations: annotationsToTakk(a.Annotations)}, nil
}

func isAlreadyResolved(i *db.HeraBoardItem, action db.HeraBoardFYIAction, decision, durable bool) bool {
	if decision {
		return !durable
	}
	return action.Action != "comment" && len(action.Annotations) == 0 && (i.Kind == "fyi" || i.ResolutionChoice == action.Action)
}

func validFeedback(i *db.HeraBoardItem, a db.HeraBoardFYIAction) bool {
	if a.Action == "comment" || a.Action == "comment_and_dismiss" {
		if strings.TrimSpace(a.Note) == "" && len(a.Annotations) == 0 {
			return false
		}
	}
	switch i.Kind {
	case "decision":
		return a.Action == "comment" && a.Choice == "" ||
			a.Action == "answer" && db.BoardDecisionChoiceLabel(i, a.Choice, a.Note) != ""
	case "fyi":
		return a.Action == "comment" || a.Action == "comment_and_dismiss" || a.Action == "dismiss" && len(a.Annotations) == 0
	default:
		if a.Action == "send_back" {
			// Only an open action or unstarted todo can be returned, and never
			// without a reason.
			return (i.Kind == "action" || i.Kind == "todo" && i.StartedAt == nil) && i.SentBack == nil && a.Choice == "" &&
				(strings.TrimSpace(a.Note) != "" || len(a.Annotations) > 0)
		}
		return db.BoardHumanWorkAction(i.Kind, a.Action) && len(a.Annotations) == 0 && a.Choice == ""
	}
}

func (s *takkStore) DismissHeraBoardItem(roleID, id int64, expected time.Time, note string) (*db.HeraBoardItem, int, error) {
	if expected.IsZero() {
		return nil, 0, fmt.Errorf("%w: expected_updated_at: required", db.ErrHeraBoardInvalid)
	}
	i, err := s.resolveItem(roleID, id, "human", "", note, expected)
	if err != nil {
		return nil, 0, err
	}
	n, _, err := s.HeraBoardUnread(roleID)
	return i, n, err
}

func (s *takkStore) ResolveHeraBoardItem(roleID, id int64, by, note string) error {
	_, err := s.resolveItem(roleID, id, by, "", note, time.Time{})
	return err
}

func (s *takkStore) ResolveHeraBoardWorkItem(roleID, id int64, outcome, note string) error {
	if outcome == "" {
		return fmt.Errorf("%w: outcome: required", db.ErrHeraBoardInvalid)
	}
	if len(note) > 4096 || !utf8.ValidString(note) {
		return fmt.Errorf("%w: note: at most 4096 bytes of UTF-8", db.ErrHeraBoardInvalid)
	}
	_, err := s.resolveItem(roleID, id, "agent", outcome, note, time.Time{})
	return err
}

func (s *takkStore) resolveItem(roleID, id int64, by, outcome, note string, expected time.Time) (*db.HeraBoardItem, error) {
	if by != "agent" && by != "human" {
		return nil, fmt.Errorf("%w: resolved_by %q: must be agent or human", db.ErrHeraBoardInvalid, by)
	}
	if len(note) > 64*1024 {
		return nil, fmt.Errorf("%w: note: at most 64 KiB, got %d bytes", db.ErrHeraBoardInvalid, len(note))
	}
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	wire, err := s.item(ctx, roleID, id)
	if err != nil {
		return nil, err
	}
	i, err := s.projectOwnedItem(roleID, wire)
	if err != nil {
		return nil, err
	}
	if i.ResidentApproval {
		if by != "agent" || outcome != "" {
			return nil, s.database.ResidentApprovalResponseError(id, time.Now())
		}
		if err := s.database.WithdrawResidentApproval(id, note, time.Now()); err != nil {
			return nil, err
		}
		s.retryLifecycleJobs()
		return s.projectOwnedItem(roleID, wire)
	}
	// "dropped" on an action withdraws one the human sent back. A todo takes
	// dropped whether or not it was sent back.
	withdraw := i.Kind == "action" && outcome == "dropped"
	if outcome != "" && i.Kind != db.HeraBoardKindTask && !withdraw && !db.BoardWorkOutcome(i.Kind, outcome) {
		return nil, fmt.Errorf("%w: outcome %q: not valid for kind %q (an action is done, or dropped if sent back; a todo is done or dropped)", db.ErrHeraBoardInvalid, outcome, i.Kind)
	}
	if !i.Resolved && by == "agent" {
		if i.SentBack != nil && outcome == "" {
			return nil, fmt.Errorf("%w: item %d was sent back and is NOT done: rewrite it, or resolve it with outcome \"dropped\" to withdraw it (\"done\" only if the work really was carried out)", db.ErrHeraBoardInvalid, id)
		}
		if i.SentBack == nil && withdraw {
			return nil, fmt.Errorf("%w: item %d: only a sent-back action can be dropped", db.ErrHeraBoardInvalid, id)
		}
	}
	if i.Kind == db.HeraBoardKindTask {
		if by != "agent" {
			return nil, fmt.Errorf("%w: item %d: only the owning agent resolves a task", db.ErrHeraBoardInvalid, id)
		}
		if outcome == "" {
			outcome = "done"
		}
		if err := db.CheckBoardTaskResolution(outcome, note); err != nil {
			return nil, err
		}
	}
	if i.Resolved {
		if (outcome == "" || i.ResolutionChoice == outcome) &&
			(expected.IsZero() || i.ResolvedBy == by && i.ResolutionNote == note) {
			return i, nil
		}
		return nil, db.ErrHeraBoardResolved
	}
	if !expected.IsZero() && !i.UpdatedAt.Equal(expected) {
		return nil, db.ErrHeraBoardConflict
	}
	r := client.Response{ActionID: rand.Text(), ItemID: id, ExpectedRevision: wire.Revision, Note: note}
	if strings.ContainsRune(note, 0) && by == "human" && (i.Kind == "decision" || i.Kind == "fyi") {
		r.Note = boardNotePrefix + r.ActionID
		if err := s.database.SaveBoardNote(roleID, id, r.Note, note); err != nil {
			return nil, err
		}
	}
	switch i.Kind {
	case db.HeraBoardKindTask:
		task, err := s.database.ResolveHeraBoardTaskState(i, outcome, note, time.Now())
		if err != nil {
			return nil, err
		}
		r.Action, r.ExpectedGeneration = outcome, &wire.StorageGeneration
		r.Fields, err = taskFields(task, true)
		if err != nil {
			return nil, err
		}
	case "action", "todo":
		if by == "human" {
			return nil, fmt.Errorf("%w: item %d: an %s is completed with a work action, not a dismissal", db.ErrHeraBoardInvalid, id, i.Kind)
		}
		r.Action = outcome
		switch {
		case r.Action == "":
			r.Action = "done"
		case withdraw:
			r.Action = "dismiss"
		}
	default:
		r.Action = "dismiss"
	}
	var response client.ResponsesResult
	if by == "human" {
		response, err = s.client.RespondAsHuman(ctx, wire.BoardID, s.humanID, []client.Response{r})
	} else {
		response, err = s.client.Respond(ctx, wire.BoardID, []client.Response{r})
	}
	if err != nil {
		return nil, itemError("resolve item", err)
	}
	if len(response.Results) != 1 {
		return nil, unavailable("resolve item", errors.New("response count mismatch"))
	}
	result := response.Results[0]
	if result.Receipt == nil {
		switch result.Outcome {
		case "conflict":
			return nil, db.ErrHeraBoardConflict
		case "closed":
			return nil, db.ErrHeraBoardResolved
		case "not_found":
			return nil, db.ErrHeraBoardNotFound
		default:
			return nil, fmt.Errorf("%w: Takk answered %q to resolving item %d", db.ErrHeraBoardInvalid, result.Outcome, id)
		}
	}
	if s.claimResponseEvent(wire.BoardID, r.ActionID) {
		s.emitChanges(ctx, roleID, boardChange{id, "resolved"})
	}
	return s.projectNote(roleID, result.Receipt.Item)
}
