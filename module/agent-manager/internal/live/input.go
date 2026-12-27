package live

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	maxPrompt      = 1 << 20
	maxAttachments = 64
	maxReferences  = 64

	modeSend  = ""
	modeQueue = "queue"
	modeSteer = "steer"
)

// attachment is a file or directory as the plugin gets it.
type attachment struct {
	Type string `json:"type"`
	Path string `json:"path"`
	Name string `json:"name"`
	URI  string `json:"uri"`
	// MIMEType is of an image.
	MIMEType string `json:"mimeType,omitempty"`
}

// attach describes the file or directory at path. A picture of a type the agent takes is an image.
func attach(path string, imageTypes []string) (attachment, error) {
	refused := invalid("agents.invalidAttachment", "An attachment is an absolute path to an existing file or directory.")
	info, err := os.Stat(path)
	if err != nil || !filepath.IsAbs(path) {
		return attachment{}, refused
	}
	uri, err := fileURI(path)
	if err != nil {
		return attachment{}, refused
	}
	attached := attachment{Type: "file", Path: path, Name: filepath.Base(path), URI: uri}
	switch {
	case info.IsDir():
		attached.URI = strings.TrimSuffix(uri, "/") + "/"
	case info.Mode().IsRegular() && len(imageTypes) > 0:
		if kind := contentType(path); slices.Contains(imageTypes, kind) {
			attached.Type, attached.MIMEType = "image", kind
		}
	}
	return attached, nil
}

// contentType is what a file starts like.
func contentType(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	head := make([]byte, 16)
	read, _ := file.Read(head)
	return http.DetectContentType(head[:read])
}

// tell sends the plugin of a session a message about it.
func tell(s *session, method string, params any) error {
	if s.link.Notify("lithe/host/agents/"+method, params) != nil {
		return agents.Refuse(coreapi.CodeProcessFailed, "agents.backendUnavailable", "The agent plugin's backend is not running.")
	}
	return nil
}

func sendInput(s *session, in *input, turn uint64, steer bool) error {
	params := struct {
		Session     string                     `json:"session"`
		Turn        uint64                     `json:"turn"`
		Text        string                     `json:"text"`
		Attachments []attachment               `json:"attachments,omitempty"`
		References  []agents.ComposerReference `json:"references,omitempty"`
		Mode        string                     `json:"mode,omitempty"`
		Input       string                     `json:"input,omitempty"`
	}{Session: s.id, Turn: turn, Text: in.Text, Attachments: in.attached, References: in.References}
	if steer {
		params.Mode, params.Input = modeSteer, in.ID
	}
	return tell(s, "didPrompt", params)
}

// publish shows what the user can do in a session now. r.mu is held.
func (r *Runtime) publish(s *session) {
	if !s.closed {
		r.push(s.id, agents.Event{Kind: "interactionState", InteractionState: s.interaction()})
	}
}

// startTurn opens the next turn with an input. r.mu is held.
func (r *Runtime) startTurn(s *session, in *input) error {
	if err := sendInput(s, in, s.last+1, false); err != nil {
		return err
	}
	s.last++
	s.active, s.paused = s.last, false
	prompt := agents.Event{Kind: "promptDispatched", Content: &in.QueuedInput}
	started := agents.Event{Kind: "turnStarted"}
	prompt.Turn, started.Turn = s.active, s.active
	r.push(s.id, prompt)
	r.push(s.id, started)
	return nil
}

// advance sends the first input of the queue when the agent is free. r.mu is held.
func (r *Runtime) advance(s *session) {
	if s.closed || s.active != 0 || s.paused || len(s.queue) == 0 {
		return
	}
	if err := r.startTurn(s, s.queue[0]); err != nil {
		s.paused = true
		r.failed("agent_input", err)
		return
	}
	s.queue = s.queue[1:]
}

func (r *Runtime) prompt(_ context.Context, request agents.InputRequest) (agents.TurnAnswer, error) {
	var none agents.TurnAnswer
	switch {
	case len(request.Text) > maxPrompt || strings.TrimSpace(request.Text) == "" && len(request.Attachments) == 0:
		return none, invalid("agents.invalidPrompt", "A prompt has text of at most 1 MiB, or attachments.")
	case len(request.Attachments) > maxAttachments:
		return none, invalid("agents.tooManyAttachments", "A prompt carries at most 64 attachments.")
	case len(request.References) > maxReferences:
		return none, invalid("agents.tooManyReferences", "A prompt carries at most 64 references.")
	case slices.ContainsFunc(request.References, func(reference agents.ComposerReference) bool { return !reference.Valid() }):
		return none, invalid("agents.invalidReferences", "A reference needs a kind, an ID of 1–256 bytes and a valid name of 1–128 bytes.")
	case !slices.Contains([]string{modeSend, modeQueue, modeSteer}, request.Mode) || request.RetrySerial != 0 && request.Mode != modeSend:
		return none, invalid("agents.invalidInputMode", "An input opens a turn, waits in the queue or steers; only one that opens a turn can be a retry.")
	}
	r.mu.Lock()
	s, err := r.session(request.Session)
	r.mu.Unlock()
	if err != nil {
		return none, err
	}
	in := &input{QueuedInput: agents.QueuedInput{Text: request.Text, Attachments: request.Attachments, References: agents.ReconcileReferences(request.Text, request.References)}}
	for _, attached := range request.Attachments {
		described, err := attach(attached.Path, s.agent.Declared.Native.ImageTypes)
		if err != nil {
			return none, err
		}
		in.attached = append(in.attached, described)
	}
	beside, _ := json.Marshal([]any{in.attached, in.References})
	in.size = len(in.Text) + len(beside)

	r.mu.Lock()
	defer r.mu.Unlock()
	if s.closed {
		return none, invalid("agents.unknownSession", "The agent session is closing.")
	}
	turn := s.last + 1
	switch request.Mode {
	case modeSend:
		if request.RetrySerial != 0 {
			paths := make([]string, len(request.Attachments))
			for i, attached := range request.Attachments {
				paths[i] = attached.Path
			}
			if v := r.views[s.id]; v == nil || !v.canRetry(request.RetrySerial, request.Text, paths) {
				return none, invalid("agents.retryUnavailable", "The original prompt is no longer available.")
			}
		}
		if s.active != 0 || len(s.queue) > 0 {
			return none, invalid("agents.turnInProgress", "Send a running-turn input or queue this prompt.")
		}
		err = r.startTurn(s, in)
	case modeQueue:
		if len(s.queue) >= maxQueued || s.queuedBytes()+in.size > maxQueuedBytes {
			return none, invalid("agents.queueFull", "The queue holds at most eight prompts and four MiB; remove or send an entry first.")
		}
		s.name(in)
		s.queue = append(slices.Clip(s.queue), in)
		r.advance(s)
	case modeSteer:
		s.name(in)
		turn, err = s.active, r.steer(s, in, request.ExpectedTurn)
	}
	if err != nil {
		return none, err
	}
	r.publish(s)
	return agents.TurnAnswer{Turn: turn}, nil
}

// name gives an input that may wait an ID.
func (t *turns) name(in *input) {
	t.inputs++
	in.ID = "input-" + strconv.Itoa(t.inputs)
}

// steer gives the turn in progress an input. r.mu is held.
func (r *Runtime) steer(s *session, in *input, expected uint64) error {
	switch {
	case !s.steers || s.stopping || s.steering != nil:
		return invalid("agents.steeringUnavailable", "The agent cannot take a running-turn input now.")
	case expected == 0 || expected != s.active:
		return invalid("agents.turnChanged", "The active turn changed; send this as a new prompt or queue it.")
	case len(r.refused) >= maxRefused || r.refusedBytes+in.size > maxRefusedBytes:
		return invalid("agents.interactionBusy", "Restore pending rejected inputs before sending another running-turn input.")
	}
	if err := sendInput(s, in, s.active, true); err != nil {
		return err
	}
	s.steering, s.steeringTurn = in, s.active
	return nil
}

func (r *Runtime) updateQueue(_ context.Context, request agents.QueueRequest) (nothing, error) {
	changes := 0
	for _, asked := range []bool{request.Remove != "", request.Move != nil, request.Steer != ""} {
		if asked {
			changes++
		}
	}
	if changes > 1 || request.Steer != "" && request.Resume || request.Steer == "" && request.ExpectedTurn != 0 {
		return nothing{}, invalid("agents.invalidQueueUpdate", "Change one queued input at a time; steer cannot resume and only steer takes expectedTurn.")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.session(request.Session)
	if err != nil {
		return nothing{}, err
	}
	if s.closed || request.Resume && s.stopping {
		return nothing{}, invalid("agents.turnStopping", "Wait for the current turn to stop.")
	}
	if changes == 1 {
		id := request.Remove + request.Steer
		if request.Move != nil {
			id = request.Move.Input
		}
		at := slices.IndexFunc(s.queue, func(waiting *input) bool { return waiting.ID == id })
		if at < 0 {
			return nothing{}, invalid("agents.inputNotQueued", "This input is no longer queued.")
		}
		in := s.queue[at]
		if request.Steer != "" {
			if err := r.steer(s, in, request.ExpectedTurn); err != nil {
				return nothing{}, err
			}
		}
		s.queue = slices.Delete(slices.Clone(s.queue), at, at+1)
		if request.Move != nil {
			s.queue = slices.Insert(s.queue, min(max(request.Move.To, 0), len(s.queue)), in)
		}
	}
	if request.Resume {
		s.paused = false
		r.advance(s)
	}
	r.publish(s)
	return nothing{}, nil
}

func (r *Runtime) cancel(_ context.Context, request agents.SessionRequest) (agents.TurnAnswer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.session(request.Session)
	if err != nil {
		return agents.TurnAnswer{}, err
	}
	answer := agents.TurnAnswer{Turn: s.active}
	if s.active == 0 {
		return answer, invalid("agents.noTurnInProgress", "The agent is not working on a prompt.")
	}
	if s.stopping {
		return answer, nil
	}
	if err := tell(s, "didCancel", map[string]any{"session": s.id, "turn": s.active}); err != nil {
		return answer, err
	}
	s.stopping, s.paused = true, true
	r.publish(s)
	return answer, nil
}

func (r *Runtime) respondPermission(_ context.Context, request agents.PermissionResponse) (agents.TurnAnswer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.session(request.Session)
	if err != nil {
		return agents.TurnAnswer{}, err
	}
	at := slices.IndexFunc(s.pending, func(waiting agents.Permission) bool { return waiting.Permission == request.Permission })
	if at < 0 {
		return agents.TurnAnswer{}, invalid("agents.permissionNotPending", "The agent is not waiting for this answer.")
	}
	waiting := s.pending[at]
	if !slices.ContainsFunc(waiting.Options, func(option agents.PermissionOption) bool { return option.ID == request.Option }) {
		return agents.TurnAnswer{}, invalid("agents.unknownPermissionOption", "The agent is not waiting for this answer.")
	}
	if err := tell(s, "didDecidePermission", map[string]any{
		"session": s.id, "turn": waiting.Turn, "permission": request.Permission, "option": request.Option,
	}); err != nil {
		return agents.TurnAnswer{}, err
	}
	s.pending = slices.Delete(slices.Clone(s.pending), at, at+1)
	decided := agents.Event{Kind: "permissionDecided", Permission: request.Permission, Option: request.Option}
	decided.Turn = waiting.Turn
	r.push(s.id, decided)
	return agents.TurnAnswer{Turn: waiting.Turn}, nil
}

func (r *Runtime) setConfigOption(_ context.Context, request agents.ConfigChange) (nothing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.session(request.Session)
	if err != nil {
		return nothing{}, err
	}
	at := slices.IndexFunc(s.settings, func(setting agents.ConfigOption) bool { return setting.ID == request.Option })
	if at < 0 {
		return nothing{}, invalid("agents.unknownConfigOption", "The agent did not offer this setting or value.")
	}
	if !slices.ContainsFunc(s.settings[at].Options, func(value agents.ConfigValue) bool { return value.Value == request.Value }) {
		return nothing{}, invalid("agents.unknownConfigValue", "The agent did not offer this setting or value.")
	}
	return nothing{}, tell(s, "didSetConfigOption", request)
}

func (r *Runtime) respondQuestion(_ context.Context, request agents.QuestionResponse) (agents.TurnAnswer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.session(request.Session)
	if err != nil {
		return agents.TurnAnswer{}, err
	}
	at := s.question(request.Request)
	if at < 0 || s.closed || s.stopping || slices.Contains(s.answering, request.Request) {
		return agents.TurnAnswer{}, invalid("agents.questionNotPending", "This question is no longer waiting for an answer.")
	}
	asked := s.questions[at]
	if !validAnswers(asked.Questions, request.Answers, request.Cancelled) {
		return agents.TurnAnswer{}, invalid("agents.invalidQuestionAnswer", "Answer each question using its options or allowed text.")
	}
	answers := make([]map[string]any, len(request.Answers))
	for i, answer := range request.Answers {
		answers[i] = map[string]any{"question": answer.Question, "options": append([]string{}, answer.Options...), "text": answer.Text}
	}
	if err := tell(s, "didAnswerQuestion", map[string]any{
		"session": s.id, "turn": asked.Turn, "request": request.Request, "answers": answers, "cancelled": request.Cancelled,
	}); err != nil {
		return agents.TurnAnswer{}, err
	}
	s.answering = append(slices.Clip(s.answering), request.Request)
	r.publish(s)
	return agents.TurnAnswer{Turn: asked.Turn}, nil
}

func validAnswers(questions []agents.Question, answers []agents.QuestionAnswer, cancelled bool) bool {
	if cancelled {
		return len(answers) == 0
	}
	if len(answers) != len(questions) {
		return false
	}
	return !slices.ContainsFunc(questions, func(question agents.Question) bool {
		at := slices.IndexFunc(answers, func(answer agents.QuestionAnswer) bool { return answer.Question == question.ID })
		return at < 0 || !validAnswer(&question, &answers[at])
	})
}

func validAnswer(question *agents.Question, answer *agents.QuestionAnswer) bool {
	if len(answer.Options) > 1 && !question.Multiple || answer.Text != "" && !question.AllowText || len(answer.Text) > maxQuestionText {
		return false
	}
	for i, chosen := range answer.Options {
		if slices.Contains(answer.Options[:i], chosen) ||
			!slices.ContainsFunc(question.Options, func(option agents.QuestionOption) bool { return option.ID == chosen }) {
			return false
		}
	}
	return len(answer.Options) > 0 || strings.TrimSpace(answer.Text) != ""
}
