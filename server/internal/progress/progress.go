package progress

import (
	"io"
	"sync"
)

type Task struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

var (
	mu    sync.Mutex
	tasks []Task
)

func Start(id, label string, total int64) {
	set(Task{ID: id, Label: label, Total: total, State: "running"})
}

func Update(id, label string, done, total int64) {
	mu.Lock()
	defer mu.Unlock()
	if t := find(id); t != nil {
		if label != "" {
			t.Label = label
		}
		t.Done, t.Total = done, total
	}
}

func Add(id string, n int64) {
	mu.Lock()
	defer mu.Unlock()
	if t := find(id); t != nil {
		t.Done += n
	}
}

func Finish(id string, err error) {
	mu.Lock()
	defer mu.Unlock()
	if t := find(id); t != nil {
		t.State = "done"
		if err != nil {
			t.State, t.Error = "failed", err.Error()
		}
	}
}

func Running(id string) bool {
	mu.Lock()
	defer mu.Unlock()
	t := find(id)
	return t != nil && t.State == "running"
}

func Snapshot() []Task {
	mu.Lock()
	defer mu.Unlock()
	return append([]Task{}, tasks...)
}

func Reader(id string, r io.Reader) io.Reader { return &reader{r, id} }

type reader struct {
	io.Reader
	id string
}

func (r *reader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	Add(r.id, int64(n))
	return n, err
}

func set(t Task) {
	mu.Lock()
	defer mu.Unlock()
	if old := find(t.ID); old != nil {
		*old = t
		return
	}
	tasks = append(tasks, t)
}

func find(id string) *Task {
	for i := range tasks {
		if tasks[i].ID == id {
			return &tasks[i]
		}
	}
	return nil
}
