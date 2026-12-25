package ai

import (
	"context"
	"fmt"

	"workbench/internal/messages"
	"workbench/internal/secrets"
)

// Summary is what an AI wrote about a thread, or about what is new in a channel. It is stored nowhere.
type Summary struct {
	Service, Model       string
	About, Decided, Open []Point
	MessageIDs           []string // everything that was sent
	Replies, SentReplies int      // all of the thread's, and those that were sent. Of a channel, all new messages
	Outdated             bool     // whether something changed while the AI read it
}

// Summarize sends a thread to the service that the owners chose for summaries.
func (s *Services) Summarize(ctx context.Context, workspaceID, userID, channelID, firstID string, agreed Agreed) (Summary, error) {
	summary, err := s.summarize(ctx, errand{
		workspaceID: workspaceID, userID: userID, channelID: channelID, firstID: firstID, agreed: agreed,
		orders: threadOrders, replies: true,
	}, mostAbout)
	if err != nil {
		return Summary{}, fmt.Errorf("summarize a thread: %w", err)
	}
	return summary, nil
}

// CatchUp does the same with what a channel shows after the message with a number. The page knows where
// the person started to read. The server doesn't, because reading moves their mark.
func (s *Services) CatchUp(ctx context.Context, workspaceID, userID, channelID string, after int64, agreed Agreed) (Summary, error) {
	summary, err := s.summarize(ctx, errand{
		workspaceID: workspaceID, userID: userID, channelID: channelID, after: after, agreed: agreed,
		orders: channelOrders,
	}, mostTopics)
	if err != nil {
		return Summary{}, fmt.Errorf("summarize new messages: %w", err)
	}
	summary.SentReplies = len(summary.MessageIDs)
	return summary, nil
}

func (s *Services) summarize(ctx context.Context, ask errand, mostAbout int) (summary Summary, err error) {
	ask.kind = Summaries
	ask.use = func(answer string, thread messages.ThreadText, key secrets.Text) (usable bool) {
		summary.About, summary.Decided, summary.Open, usable = readSummary(answer, thread.Messages, key, mostAbout)
		return usable
	}
	sent, err := s.send(ctx, ask)
	if err != nil {
		return Summary{}, err
	}
	summary.Service, summary.Model, summary.Replies, summary.Outdated = ask.agreed.Name, sent.model, sent.thread.Replies, sent.outdated
	for _, line := range sent.thread.Messages {
		summary.MessageIDs = append(summary.MessageIDs, line.ID)
		if line.Reply {
			summary.SentReplies++
		}
	}
	return summary, nil
}
