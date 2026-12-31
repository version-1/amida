package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRecordApprovalAcrossConnections(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	openDB := func() *Store {
		db, err := Open(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	first, second := openDB(), openDB()
	instance := uuid.New()
	a := Approval{ID: uuid.NewString(), InstanceID: instance, Generation: 1, RequestID: "1", Deadline: time.Now().Add(time.Minute), Choices: []string{"accept", "decline"}}
	if err := first.SaveApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	if ok, err := second.RecordApproval(ctx, uuid.New(), a.ID, "accept"); ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := second.RecordApproval(ctx, instance, a.ID, "cancel"); ok || err != nil {
		t.Fatal(ok, err)
	}
	start := make(chan struct{})
	results := make(chan bool, 2)
	answer := func(ctx context.Context, db *Store, decision string) {
		<-start
		ok, err := db.RecordApproval(ctx, instance, a.ID, decision)
		if err != nil {
			t.Error(err)
		}
		results <- ok
	}
	go answer(ctx, first, "accept")
	go answer(ctx, second, "decline")
	close(start)
	wonFirst, wonSecond := <-results, <-results
	if wonFirst == wonSecond {
		t.Fatal("expected exactly one winning update")
	}
	a.ID = uuid.NewString()
	if err := second.SaveApproval(ctx, a); err == nil {
		t.Fatal("duplicate generation and request ID")
	}
	a.Generation++
	a.Deadline = time.Now().Add(-time.Second)
	if err := first.SaveApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	if ok, err := second.RecordApproval(ctx, instance, a.ID, "accept"); ok || err != nil {
		t.Fatal(ok, err)
	}
}
