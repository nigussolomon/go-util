package gocrud

import (
	"database/sql"
	"errors"
	"net/http"
	"testing"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

func TestStatusPipeline(t *testing.T) {
	db := testDB(t, &Post{}, &Author{})
	actions := []string{}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		StatusPipeline: &StatusPipelineConfig{
			Field:   "status",
			Initial: "draft",
			Transitions: []Transition{
				{From: "draft", To: []string{"pending"}},
				{From: "pending", To: []string{"approved", "rejected"}},
				{From: "approved", To: []string{"published"}, Action: func(ctx *TransitionContext) error {
					actions = append(actions, "published")
					return nil
				}},
			},
			OnTransition: func(ctx *TransitionContext) error {
				actions = append(actions, ctx.From+"->"+ctx.To)
				return nil
			},
		},
	})

	created, err := service.Create(testContext(), CreatePostDTO{Title: "status test"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != "draft" {
		t.Fatalf("initial status = %q", created.Status)
	}

	if _, err := service.ChangeStatus(testContext(), created.ID, "approved"); err == nil {
		t.Fatal("invalid transition accepted")
	} else if appErr, ok := goerror.As(err); !ok || appErr.Key != goerror.CRUDStatusInvalidTransition {
		t.Fatalf("err = %#v", err)
	}
	if _, err := service.ChangeStatus(testContext(), created.ID, "pending"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ChangeStatus(testContext(), created.ID, "approved"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ChangeStatus(testContext(), created.ID, "published"); err != nil {
		t.Fatal(err)
	}
	want := []string{"draft->pending", "pending->approved", "published", "approved->published"}
	if len(actions) != len(want) {
		t.Fatalf("actions = %v", actions)
	}
	for index := range want {
		if actions[index] != want[index] {
			t.Fatalf("actions = %v, want %v", actions, want)
		}
	}
}

func TestStatusCreateRejectsUnexpectedStatus(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		StatusPipeline: &StatusPipelineConfig{Field: "status", Initial: "draft"},
	})
	_, err := service.Create(testContext(), CreatePostDTO{Title: "x", Status: "approved"})
	if err == nil {
		t.Fatal("explicit status accepted")
	}
}

func TestApprovalPipelineLifecycle(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		ApprovalPipeline: &ApprovalPipelineConfig{InitialStatus: "draft"},
	})

	created, err := service.Create(userContext(1), CreatePostDTO{Title: "approval test"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := service.GetApproval(testContext(), created.ID)
	if err != nil || view.Approval.Status != "draft" {
		t.Fatalf("approval = %#v, %v", view, err)
	}

	if _, err := service.ApproveApproval(userContext(2), created.ID); err == nil {
		t.Fatal("approve from draft allowed")
	}
	if _, err := service.SubmitApproval(userContext(1), created.ID); err != nil {
		t.Fatal(err)
	}
	approved, err := service.ApproveApproval(userContext(2), created.ID)
	if err != nil || approved.Status != "approved" {
		t.Fatalf("approve = %#v, %v", approved, err)
	}
	if approved.DecidedAt == nil || approved.DecidedBy != "2" {
		t.Fatalf("decision metadata = %#v", approved)
	}
}

func TestResubmitCheck(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		ApprovalPipeline: &ApprovalPipelineConfig{
			InitialStatus: "draft",
			ResubmitCheck: &ResubmitCheck{Mode: "all"},
		},
	})
	created, err := service.Create(userContext(1), CreatePostDTO{Title: "original"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SubmitApproval(userContext(1), created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RequestModification(userContext(2), created.ID, RequestModificationPayload{
		Modifications: []ApprovalModification{{Field: "title", WantedValue: "changed"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ResubmitApproval(userContext(1), created.ID); err == nil {
		t.Fatal("resubmit accepted without changes")
	} else if appErr, ok := goerror.As(err); !ok || appErr.Key != goerror.CRUDApprovalResubmitNotSatisfied {
		t.Fatalf("err = %#v", err)
	}

	if _, err := service.Update(userContext(1), created.ID, UpdatePostDTO{Title: "changed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ResubmitApproval(userContext(1), created.ID); err != nil {
		t.Fatalf("resubmit after change failed: %v", err)
	}
}

func TestVisibleStatuses(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		ApprovalPipeline: &ApprovalPipelineConfig{
			InitialStatus:   "submitted",
			VisibleStatuses: []string{"approved"},
		},
	})
	created, err := service.Create(userContext(1), CreatePostDTO{Title: "hidden"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := service.FindAll(testContext(), ListQuery{Page: 1, Limit: 10, IncludeTotal: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 0 {
		t.Fatalf("unapproved record visible: %#v", list.Data)
	}
	if _, err := service.ApproveApproval(userContext(2), created.ID); err != nil {
		t.Fatal(err)
	}
	list, err = service.FindAll(testContext(), ListQuery{Page: 1, Limit: 10, IncludeTotal: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 1 {
		t.Fatalf("approved record not visible: %#v", list.Data)
	}
}

func TestCursorPagination(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{})
	for index := 0; index < 5; index++ {
		if _, err := service.Create(testContext(), CreatePostDTO{Title: "x"}); err != nil {
			t.Fatal(err)
		}
	}

	first, err := service.FindAllWithCursor(testContext(), ListQuery{Limit: 2, IncludeTotal: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Data) != 2 || !first.Meta.HasMore || first.Meta.NextCursor == "" || first.Meta.Total == nil || *first.Meta.Total != 5 {
		t.Fatalf("first = %#v", first)
	}

	second, err := service.FindAllWithCursor(testContext(), ListQuery{Limit: 2, Cursor: first.Meta.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Data) != 2 || second.Data[0].ID == first.Data[0].ID {
		t.Fatalf("second = %#v", second)
	}

	_, err = service.FindAllWithCursor(testContext(), ListQuery{Limit: 2, Cursor: "not-base64!!"})
	if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid cursor err = %#v", err)
	}
}

func TestUpdateInvokesStatusPipelineCallbacks(t *testing.T) {
	type updateWithStatusDTO struct {
		Title  string `json:"title,omitempty"`
		Status string `json:"status,omitempty"`
	}
	db := testDB(t, &Post{})
	var events []string
	failOnPublish := false
	service := New[Post, CreatePostDTO, updateWithStatusDTO](db, Options[Post]{
		StatusPipeline: &StatusPipelineConfig{
			Field:   "status",
			Initial: "draft",
			Transitions: []Transition{
				{
					From: "draft",
					To:   []string{"published"},
					Action: func(ctx *TransitionContext) error {
						events = append(events, "action:"+ctx.From+"->"+ctx.To)
						if failOnPublish {
							return errors.New("callback boom")
						}
						return nil
					},
				},
			},
			OnTransition: func(ctx *TransitionContext) error {
				events = append(events, "on:"+ctx.From+"->"+ctx.To)
				return nil
			},
		},
	})

	created, err := service.Create(testContext(), CreatePostDTO{Title: "draft post"})
	if err != nil {
		t.Fatal(err)
	}
	// Same-status update must not fire callbacks.
	if _, err := service.Update(testContext(), created.ID, updateWithStatusDTO{Title: "still draft", Status: "draft"}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("same-status update fired callbacks: %v", events)
	}

	// Failing callback must roll back the status change.
	failOnPublish = true
	if _, err := service.Update(testContext(), created.ID, updateWithStatusDTO{Status: "published"}); err == nil {
		t.Fatal("expected callback error")
	}
	var reloaded Post
	if err := db.First(&reloaded, created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != "draft" {
		t.Fatalf("status persisted despite callback rollback: %q", reloaded.Status)
	}

	// Successful status transition fires Action then OnTransition.
	events = nil
	failOnPublish = false
	if _, err := service.Update(testContext(), created.ID, updateWithStatusDTO{Status: "published"}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0] != "action:draft->published" || events[1] != "on:draft->published" {
		t.Fatalf("events = %v", events)
	}
}

func TestApprovalRequestModificationCASConflict(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		ApprovalPipeline: &ApprovalPipelineConfig{
			InitialStatus: "submitted",
		},
	})
	created, err := service.Create(userContext(1), CreatePostDTO{Title: "cas post"})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a concurrent approval changing status to "approved" right before
	// RequestModification's conditional CAS UPDATE runs (sharing the tx conn).
	fired := false
	if err := db.Callback().Update().Before("gorm:update").Register("test:approval_cas_loss", func(tx *gorm.DB) {
		if fired || tx.Statement.Table != (ApprovalStatus{}).TableName() {
			return
		}
		fired = true
		if err := tx.Session(&gorm.Session{NewDB: true}).Exec(
			"UPDATE approval_statuses SET status = ? WHERE entity_id = ?",
			"approved", created.ID,
		).Error; err != nil {
			t.Errorf("simulate concurrent approval: %v", err)
		}
	}); err != nil {
		t.Fatal(err)
	}

	_, err = service.RequestModification(userContext(2), created.ID, RequestModificationPayload{
		Modifications: []ApprovalModification{{Field: "title", WantedValue: "new"}},
	})
	if !fired {
		t.Fatal("CAS simulation callback did not fire")
	}
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.CRUDApprovalIllegalTransition {
		t.Fatalf("err = %#v, want CRUDApprovalIllegalTransition", err)
	}
	var row ApprovalStatus
	if err := db.Where("entity_id = ?", created.ID).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != "submitted" {
		t.Fatalf("status overwritten to %q, want submitted (rolled back)", row.Status)
	}
	var historyCount int64
	if err := db.Model(&ApprovalModificationHistory{}).Count(&historyCount).Error; err != nil {
		t.Fatal(err)
	}
	if historyCount != 0 {
		t.Fatalf("history rows created on CAS conflict: %d", historyCount)
	}
}

func TestApprovalResubmitRunsCheckInsideTransaction(t *testing.T) {
	db := testDB(t, &Post{})
	var recordQueries bool
	var entityReadInTx, approvalReadInTx bool
	if err := db.Callback().Query().Before("gorm:query").Register("test:resubmit_tx_check", func(tx *gorm.DB) {
		if !recordQueries {
			return
		}
		_, inTx := tx.Statement.ConnPool.(*sql.Tx)
		switch tx.Statement.Table {
		case "posts":
			entityReadInTx = entityReadInTx || inTx
		case (ApprovalStatus{}).TableName():
			approvalReadInTx = approvalReadInTx || inTx
		}
	}); err != nil {
		t.Fatal(err)
	}

	satisfied := false
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		ApprovalPipeline: &ApprovalPipelineConfig{
			InitialStatus: "draft",
			ResubmitCheck: &ResubmitCheck{
				CustomChecker: func(ctx ResubmitCheckContext) bool {
					return satisfied
				},
			},
		},
	})
	created, err := service.Create(userContext(1), CreatePostDTO{Title: "orig"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SubmitApproval(userContext(1), created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RequestModification(userContext(2), created.ID, RequestModificationPayload{
		Modifications: []ApprovalModification{{Field: "title", WantedValue: "fixed"}},
	}); err != nil {
		t.Fatal(err)
	}

	recordQueries = true
	if _, err := service.ResubmitApproval(userContext(1), created.ID); err == nil {
		t.Fatal("expected resubmit rejection")
	} else if appErr, ok := goerror.As(err); !ok || appErr.Key != goerror.CRUDApprovalResubmitNotSatisfied {
		t.Fatalf("err = %#v, want CRUDApprovalResubmitNotSatisfied", err)
	}
	if !entityReadInTx || !approvalReadInTx {
		t.Fatalf("ResubmitApproval reads not inside tx: entityInTx=%v approvalInTx=%v", entityReadInTx, approvalReadInTx)
	}

	satisfied = true
	if _, err := service.ResubmitApproval(userContext(1), created.ID); err != nil {
		t.Fatalf("resubmit failed: %v", err)
	}
}
