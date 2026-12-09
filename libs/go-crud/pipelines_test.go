package gocrud

import (
	"net/http"
	"testing"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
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
