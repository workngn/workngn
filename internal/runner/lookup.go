package runner

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/workspace"
)

// Each stretch of a run counts its requests in its own range. A run can't have so many in one stretch.
const requestsInStretch = 1000

var lookUpPauses = []time.Duration{time.Second, 3 * time.Second} // before we ask again. A test shortens them

// counted returns a function that sends one request after the other, each with a number of its own. If an
// answer gets lost, it sends the same number again, and the server knows it. send says if the server counted
// the request, and the agent never chooses a number.
func counted(run api.RunForRunner) func(ctx context.Context, send func(number int) (counts bool, err error)) error {
	var mu sync.Mutex // one after the other, in the order of the numbers
	next := 1
	if run.Stretch != nil {
		next += (run.Stretch.Number - 1) * requestsInStretch
	}
	return func(ctx context.Context, send func(int) (bool, error)) error {
		mu.Lock()
		defer mu.Unlock()
		for try := 0; ; try++ {
			counts, err := send(next)
			lost := err != nil && isLost(err)
			if lost && try < len(lookUpPauses) {
				select { // perhaps it is written already. The same number finds it again
				case <-ctx.Done():
					return err
				case <-time.After(lookUpPauses[try]):
				}
				continue
			}
			if lost || err == nil && counts {
				next++ // the server has the number, or perhaps has it
			}
			switch {
			case refusedWith(err, api.InvalidRequest):
				return workspace.ErrWrong
			case err != nil && !lost:
				return errors.Join(workspace.ErrOver, err)
			}
			return err
		}
	}
}

// lookUp asks the server what the agent of this run wants to know, or writes what it wants to write. The
// run is fixed here.
func (s server) lookUp(run api.RunForRunner) workspace.Ask {
	count := counted(run)
	return func(ctx context.Context, request api.NewWorkspaceRequest) (answer api.WorkspaceAnswer, err error) {
		err = count(ctx, func(number int) (bool, error) {
			request.Number, answer = number, api.WorkspaceAnswer{}
			err := s.ask(ctx, "POST", "/api/v1/runner/runs/"+run.Id+"/workspace-requests", request, http.StatusOK, &answer)
			return answer.State != api.WorkspaceAnswerStateLimit, err
		})
		return answer, err
	}
}
