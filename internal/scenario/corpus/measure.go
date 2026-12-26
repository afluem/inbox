package corpus

import (
	"context"
	"errors"
	"sync"
)

// desks is how many servers read the texts at the same time. It does not
// follow the machine, so a server has seen the same mail in every run.
const desks = 8

// Measures are the results of a run.
type Measures struct {
	Version  string
	Carried  []Carried
	Shown    []Shown
	Received []Received
	Written  []Written
}

// task is what one server is started for. What a task answers goes to a place
// of its own.
type task func(ctx context.Context, d *desk) error

// each starts a server for each task, and stops the others when one fails.
func each(outer context.Context, binary string, tasks []task) (version string, err error) {
	ctx, cancel := context.WithCancel(outer)
	defer cancel()
	var wait sync.WaitGroup
	var mu sync.Mutex
	for _, do := range tasks {
		wait.Go(func() {
			seen, failed := alone(ctx, binary, do)
			mu.Lock()
			defer mu.Unlock()
			if seen != "" {
				version = seen
			}
			if failed != nil && ctx.Err() == nil {
				err = failed
				cancel()
			}
		})
	}
	wait.Wait()
	return version, errors.Join(outer.Err(), err)
}

func alone(ctx context.Context, binary string, do task) (string, error) {
	d, err := sit(ctx, binary)
	if err != nil {
		return "", err
	}
	defer d.leave()
	return d.Version, do(ctx, d)
}

func reading(texts []Text, into []Carried) []task {
	var tasks []task
	for first := range desks {
		tasks = append(tasks, func(ctx context.Context, d *desk) (err error) {
			for i := first; i < len(Carriers) && err == nil; i += desks {
				into[i], err = Carriers[i].carry(ctx, d, texts)
			}
			return err
		})
	}
	return tasks
}

// Read measures what is left of some texts in each carrier.
func Read(ctx context.Context, binary string, texts []Text) (m Measures, err error) {
	m.Carried = make([]Carried, len(Carriers))
	m.Version, err = each(ctx, binary, reading(texts, m.Carried))
	return m, err
}

// Measure runs all of a corpus against the server at a path.
func (c Corpus) Measure(ctx context.Context, binary string) (m Measures, err error) {
	m.Carried = make([]Carried, len(Carriers))
	m.Version, err = each(ctx, binary, append(reading(c.Texts, m.Carried),
		func(ctx context.Context, d *desk) error {
			for _, s := range senders {
				shown, err := s.show(ctx, d, c.Texts)
				if err != nil {
					return err
				}
				m.Shown = append(m.Shown, shown)
			}
			return nil
		},
		func(ctx context.Context, d *desk) error {
			for _, one := range c.Mail {
				got, err := one.arrive(ctx, d)
				if err != nil {
					return err
				}
				m.Received = append(m.Received, got)
			}
			return nil
		},
		func(ctx context.Context, d *desk) (err error) {
			m.Written, err = c.write(ctx, d)
			return err
		}))
	return m, err
}
