package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestHourlyWorkKeepsItsHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		start := time.Now()
		var runs int
		go cleanUpHourly(ctx, func(context.Context) error {
			runs++
			if runs == 1 {
				time.Sleep(time.Minute)
			}
			return nil
		})
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		if runs != 2 {
			t.Fatalf("cleanUpHourly ran %d times by %v, want startup and the next hour", runs, time.Since(start))
		}
	})
}

func TestHourlyClockJumps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		hours := make(chan time.Time, 1)
		var output bytes.Buffer
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
		defer slog.SetDefault(previous)
		var attempts, runs int
		go runCleanUps(ctx, hours, []func(context.Context) error{
			func(context.Context) error {
				attempts++
				if attempts == 2 || attempts == 3 {
					return errors.New("temporary failure")
				}
				return nil
			},
			func(context.Context) error { runs++; return nil },
		})
		synctest.Wait()
		start := time.Now().Round(0)
		// Count elapsed hours even if the wall clock skips or repeats an hour.
		for i, hour := range []int{1, 3, 3, 4, 5} {
			output.Reset()
			hours <- start.Add(time.Duration(hour) * time.Hour)
			synctest.Wait()
			if attempts != i+2 || runs != attempts {
				t.Fatalf("tick %d at hour %d: tasks ran %d and %d times including startup", i+1, hour, attempts, runs)
			}
			want := 0
			if i < 2 {
				want = 1
			}
			if strings.Count(output.String(), "temporary failure") != want {
				t.Fatalf("tick %d: %s", i+1, output.String())
			}
		}
	})
}
