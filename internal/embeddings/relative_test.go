package embeddings_test

import (
	"context"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/embeddings"
)

func TestWorkspaceRelativeSearcher(t *testing.T) {
	// Point to sandboxes/01_task_service
	workspace := "../../sandboxes/01_task_service"
	searcher := embeddings.NewWorkspaceRelativeSearcher(workspace, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Search for task creation methods
	res, err := searcher.SearchRelative(ctx, "create task in memory", "Task", 3)
	if err != nil {
		t.Fatalf("SearchRelative failed: %v", err)
	}

	if len(res.Matches) == 0 {
		t.Fatalf("expected matches in task_service")
	}

	foundTaskRelated := false
	for _, m := range res.Matches {
		if m.Chunk.Name == "Task" || m.Chunk.Name == "(MemoryTaskService).CreateTask" || m.Chunk.Name == "TaskService" {
			foundTaskRelated = true
			break
		}
	}

	if !foundTaskRelated {
		t.Errorf("expected Task, TaskService, or CreateTask in top results, got: %+v", res.Matches)
	}
}

