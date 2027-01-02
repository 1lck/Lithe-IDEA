package pluginservice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// lithe/host/network/download writes the answer to a GET request to a file below the context's
// state directory. The request returns at once; a subscription reports the progress and the result.

const (
	// maxDownloads is how many downloads one backend session runs at a time.
	maxDownloads = 4
	// maxDownloadRedirects is how many redirects one download follows.
	maxDownloadRedirects = 10
	// downloadProgressInterval is the pause between two progress events.
	downloadProgressInterval = 500 * time.Millisecond
)

// The reasons of a failed download that its code alone does not tell.
const (
	downloadHTTPStatus       = "httpStatus"
	downloadChecksumMismatch = "checksumMismatch"
	downloadNetwork          = "network"
)

var (
	errDownloadRedirects = errors.New("the download was redirected too often")
	errDownloadInsecure  = errors.New("the download was redirected from HTTPS to HTTP")
)

// downloadFailure is the last event of a download that wrote no file.
type downloadFailure struct {
	*pluginhost.Failure
	reason string
	status int
}

// downloadResult is the last event of a download that wrote its file.
type downloadResult struct {
	status  int
	headers http.Header
	bytes   int64
	sha256  string
}

// download is one running download. received and total are read while it runs; total is 0 until
// the server states the size.
type download struct {
	params          workflowParams
	directory       string
	transport       http.RoundTripper
	received, total atomic.Int64
}

// startDownload registers the download and runs it until it ends, or until the subscription, the
// context or the session does.
func (s *Service) startDownload(ctx context.Context, caller pluginhost.Caller, session *BackendSession, workspace WorkspaceContext, p workflowParams, transport http.RoundTripper) (string, *pluginhost.Failure) {
	directory, err := s.contextState(caller.PluginID, workspace)
	if err != nil {
		return "", failure(pluginhost.CodeHostFailure, "the workspace state directory cannot be created")
	}
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	id := s.resources.register(caller, workspace.ContextID, cancel, maxDownloads, downloadPool, false)
	if id == "" {
		cancel()
		return "", failure(CodeLimitExceeded, "The backend already runs 4 downloads.")
	}
	// The session or the workspace may have ended before the resource was there to be released.
	if _, err := s.Contexts.Lookup(p.Context); err != nil || session.isEnded() || ctx.Err() != nil {
		s.resources.dispose(caller, id)
		return "", failure(pluginhost.CodeCancelled, "The download request ended.")
	}
	d := &download{params: p, directory: directory, transport: transport}
	go func() {
		defer s.resources.dispose(caller, id)
		s.reportDownload(lifetime, caller, id, d)
	}()
	return id, nil
}

// reportDownload runs d and sends its events in order. It returns only after d gave up its file,
// so a cancelled download leaves nothing behind once its subscription is gone.
func (s *Service) reportDownload(lifetime context.Context, caller pluginhost.Caller, id string, d *download) {
	type outcome struct {
		result  downloadResult
		failure *downloadFailure
	}
	done := make(chan outcome, 1)
	go func() {
		result, failed := d.run(lifetime)
		done <- outcome{result, failed}
	}()
	ticker := time.NewTicker(downloadProgressInterval)
	defer ticker.Stop()
	sequence, reported := uint64(1), int64(-1)
	send := func(event map[string]any) {
		s.sendSubscriptionEvent(lifetime, caller, id, sequence, event)
		sequence++
	}
	for {
		select {
		case <-ticker.C:
			received := d.received.Load()
			if received == reported {
				continue
			}
			reported = received
			event := map[string]any{"state": "progress", "receivedBytes": received}
			if total := d.total.Load(); total > 0 {
				event["totalBytes"] = total
			}
			send(event)
		case end := <-done:
			if lifetime.Err() != nil {
				return // Disposed: the plugin asked for no more events.
			}
			if end.failure == nil {
				send(map[string]any{
					"state": "finished", "status": end.result.status, "headers": end.result.headers,
					"path": filepath.Join(d.directory, filepath.FromSlash(d.params.Path)), "bytes": end.result.bytes, "sha256": end.result.sha256,
				})
				return
			}
			event := map[string]any{"state": "failed", "code": end.failure.Code, "message": end.failure.Message}
			if end.failure.reason != "" {
				event["reason"] = end.failure.reason
			}
			if end.failure.status != 0 {
				event["status"] = end.failure.status
			}
			send(event)
			return
		}
	}
}

func (d *download) run(ctx context.Context) (downloadResult, *downloadFailure) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(d.params.TimeoutMilliseconds)*time.Millisecond)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, d.params.URL, nil)
	if err != nil {
		return downloadResult{}, &downloadFailure{Failure: failure(CodeInvalidParams, "The HTTP request could not be created.")}
	}
	// The file holds the bytes the server publishes, which is what a digest and a size are for, so
	// the transport must not ask for a compressed body and unpack it.
	request.Header.Set("Accept-Encoding", "identity")
	for key, value := range d.params.Headers {
		request.Header.Set(key, value)
	}
	client := &http.Client{Transport: d.transport, CheckRedirect: checkDownloadRedirect}
	response, err := client.Do(request)
	if err != nil {
		return downloadResult{}, downloadNetworkFailure(ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return downloadResult{}, &downloadFailure{
			Failure: failure(CodeFailed, "The server did not answer the download with its content."),
			reason:  downloadHTTPStatus, status: response.StatusCode,
		}
	}
	if response.ContentLength > d.params.MaximumBytes {
		return downloadResult{}, downloadTooLarge()
	}
	d.total.Store(max(response.ContentLength, 0))
	digest, failed := d.write(ctx, response.Body)
	if failed != nil {
		return downloadResult{}, failed
	}
	return downloadResult{status: response.StatusCode, headers: response.Header, bytes: d.received.Load(), sha256: digest}, nil
}

// write stores body beside the target and moves it there once it is whole and its digest fits, so
// neither a failure nor a reader ever sees half a file. Every path goes through the state
// directory's root handle, which refuses a link that leads out of it.
func (d *download) write(ctx context.Context, body io.Reader) (digest string, failed *downloadFailure) {
	refuse := func(err error) (string, *downloadFailure) {
		if ctx.Err() != nil {
			return "", &downloadFailure{Failure: hostFailureOf(ctx.Err())}
		}
		return "", &downloadFailure{Failure: failure(CodeFailed, "The downloaded file cannot be written: "+err.Error())}
	}
	root, err := os.OpenRoot(d.directory)
	if err != nil {
		return refuse(err)
	}
	defer root.Close()
	target := filepath.FromSlash(d.params.Path)
	if err := root.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return refuse(err)
	}
	partial := filepath.Join(filepath.Dir(target), ".lithe-download-"+rand.Text())
	file, err := root.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return refuse(err)
	}
	defer func() {
		if failed != nil {
			_ = file.Close()         // log-exempt: 清理性关闭：已经关闭，或失败原因已经返回。
			_ = root.Remove(partial) // log-exempt: 清理性删除：下载失败的原因已经返回。
		}
	}()
	hash := sha256.New()
	source := &downloadReader{reader: io.LimitReader(body, d.params.MaximumBytes+1), received: &d.received}
	if _, err := io.Copy(io.MultiWriter(file, hash), source); err != nil {
		if source.err != nil {
			return "", downloadNetworkFailure(ctx, source.err)
		}
		return refuse(err)
	}
	if d.received.Load() > d.params.MaximumBytes {
		return "", downloadTooLarge()
	}
	digest = hex.EncodeToString(hash.Sum(nil))
	if d.params.SHA256 != "" && digest != d.params.SHA256 {
		return "", &downloadFailure{Failure: failure(CodeFailed, "The downloaded content does not match its SHA-256."), reason: downloadChecksumMismatch}
	}
	if err := file.Close(); err != nil {
		return refuse(err)
	}
	if err := ctx.Err(); err != nil {
		return refuse(err) // Cancelled while the last bytes were checked.
	}
	if err := root.Rename(partial, target); err != nil {
		return refuse(err)
	}
	return digest, nil
}

// downloadReader counts the body's bytes and keeps its error apart from one of the file.
type downloadReader struct {
	reader   io.Reader
	received *atomic.Int64
	err      error
}

func (r *downloadReader) Read(buffer []byte) (int, error) {
	n, err := r.reader.Read(buffer)
	r.received.Add(int64(n))
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}

// checkDownloadRedirect keeps what the plugin sent for one origin away from every other one, and a
// download that began encrypted encrypted. The Referer names the previous URL with its query, so
// another origin does not get it either.
func checkDownloadRedirect(request *http.Request, via []*http.Request) error {
	if len(via) > maxDownloadRedirects {
		return errDownloadRedirects
	}
	if via[len(via)-1].URL.Scheme == "https" && request.URL.Scheme != "https" {
		return errDownloadInsecure
	}
	if downloadOrigin(request.URL) == downloadOrigin(via[0].URL) {
		return nil
	}
	kept := http.Header{}
	for _, name := range []string{"Accept", "Accept-Encoding", "Accept-Language", "User-Agent"} {
		if values := request.Header.Values(name); len(values) > 0 {
			kept[name] = values
		}
	}
	request.Header = kept
	return nil
}

func downloadOrigin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

func downloadTooLarge() *downloadFailure {
	return &downloadFailure{Failure: failure(CodeLimitExceeded, "The download exceeds its byte budget.")}
}

// downloadNetworkFailure classifies err without its text, which can hold the URL and its query.
func downloadNetworkFailure(ctx context.Context, err error) *downloadFailure {
	switch {
	case ctx.Err() != nil:
		return &downloadFailure{Failure: hostFailureOf(ctx.Err())}
	case errors.Is(err, errDownloadRedirects), errors.Is(err, errDownloadInsecure):
		reason := errDownloadRedirects
		if errors.Is(err, errDownloadInsecure) {
			reason = errDownloadInsecure
		}
		return &downloadFailure{Failure: failure(CodeFailed, reason.Error()), reason: downloadNetwork}
	case httpHeadersTooLarge(err):
		return &downloadFailure{Failure: failure(CodeLimitExceeded, "The HTTP response headers exceed their byte budget.")}
	}
	return &downloadFailure{Failure: failure(CodeFailed, "The download failed: "+httpFailureReason(err)+"."), reason: downloadNetwork}
}
