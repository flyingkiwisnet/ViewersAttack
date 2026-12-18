// Run one raid from the viewer side. No host credentials or game secret required.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Source exports only target a local development relay.
var hosted = "http://localhost:47831"

var useTerrainV3 = flag.Bool("v3", false, "Use the legacy graphics stream for comparison")
var codePattern = regexp.MustCompile("^[0-9A-F]{12}$")

type lobby struct{ origin, query string }

func parseLobby(raw string) (lobby, error) {
	origin, code := hosted, strings.ToUpper(strings.TrimSpace(raw))
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.IsAbs() {
		origin = u.Scheme + "://" + u.Host
		if origin != hosted && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") && u.Port() != "") {
			return lobby{}, errors.New("use the hosted Viewers Attack URL or a local relay URL")
		}
		code = strings.ToUpper(u.Query().Get("lobby"))
	}
	if !codePattern.MatchString(code) {
		return lobby{}, errors.New("enter a viewer link or 12-character lobby code")
	}
	return lobby{origin, "?lobby=" + code + "&guest=1"}, nil
}

var client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (l lobby) request(ctx context.Context, path string, payload any) ([]byte, bool, error) {
	method := "GET"
	var body io.Reader
	if payload != nil {
		method = "POST"
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, false, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, l.origin+path+l.query, body)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Origin", l.origin)
	req.Header.Set("Content-Type", "application/json")
	if path == "/picture" {
		req.Header.Set("X-VA-Filter", "2")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, false, fmt.Errorf("%s returned %s", path, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return data, resp.Header.Get("X-VA-Filter") == "2", err
}

type stats struct {
	withdrawNow                                                                                                   atomic.Bool
	withdrawAfter                                                                                                 time.Duration
	withdrawals, returned                                                                                         atomic.Int64
	joined, online, ready, assigned, active, moves, attacks, acks, images, received, reconnects, failed, finished atomic.Int64
}

func (s *stats) print() {
	fmt.Printf("Joined %d | online %d | confirmed %d | assigned %d | controlling %d | moves %d | attacks %d | withdraw orders %d | AI fallback %d | acknowledged %d | graphics %.2f MB (%d packets) | reconnects %d | failed %d\n",
		s.joined.Load(), s.online.Load(), s.ready.Load(), s.assigned.Load(), s.active.Load(), s.moves.Load(), s.attacks.Load(), s.withdrawals.Load(), s.returned.Load(), s.acks.Load(), float64(s.received.Load())/1e6, s.images.Load(), s.reconnects.Load(), s.failed.Load())
}

func run() error {
	raw := flag.String("lobby", "", "viewer link or hosted lobby code")
	count := flag.Int("viewers", 0, "number of guests (1-100)")
	duration := flag.Duration("timeout", 30*time.Minute, "maximum total time including the queue")
	after := flag.Duration("withdraw-after", 3*time.Minute, "withdraw after this much unpaused assault time (0 disables the timer)")
	flag.Parse()
	if *after < 0 {
		return errors.New("withdraw-after cannot be negative")
	}
	input := bufio.NewScanner(os.Stdin)
	if *raw == "" {
		fmt.Print("Viewer link or lobby code: ")
		if input.Scan() {
			*raw = input.Text()
		}
	}
	l, err := parseLobby(*raw)
	if err != nil {
		return err
	}
	if *count == 0 {
		fmt.Print("Number of simulated viewers (1-100): ")
		if input.Scan() {
			*count, _ = strconv.Atoi(strings.TrimSpace(input.Text()))
		}
	}
	if *count < 1 || *count > 100 || *duration <= 0 {
		return errors.New("choose 1-100 viewers and a positive timeout")
	}
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	ctx, done := context.WithTimeout(stop, *duration)
	defer done()
	data, _, err := l.request(ctx, "/info", nil)
	if err != nil {
		return err
	}
	var info struct{ Found, Dev, TestGuests bool }
	if err = json.Unmarshal(data, &info); err != nil {
		return err
	}
	if !info.Found {
		return errors.New("lobby unavailable. Connect RimWorld and check the link")
	}
	if !info.Dev && !info.TestGuests {
		return errors.New("guest testing is disabled on this relay")
	}
	fmt.Printf("Joining %d viewers for one raid. Wait for all to join before triggering it. Ctrl+C stops the test. Timeout %v.\n", *count, *duration)
	s := &stats{withdrawAfter: *after}
	if *after > 0 {
		fmt.Printf("Automatic withdrawal after %v of active assault per raider.\n", *after)
	}
	fmt.Println("Press Enter to withdraw all assigned raiders. Keep this window open while they walk off the map.")
	go func() {
		if input.Scan() {
			s.withdrawNow.Store(true)
			fmt.Println("Withdrawal requested. Waiting for controllable raiders to leave the map.")
		}
	}()
	var wg sync.WaitGroup
	prefix := time.Now().UnixMilli() % 100000
	for i := 1; i <= *count && ctx.Err() == nil; i++ {
		b := &bot{lobby: l, stats: s, name: fmt.Sprintf("Bot%05d-%03d", prefix, i)}
		wg.Go(func() {
			if err := b.run(ctx); err != nil && ctx.Err() == nil {
				s.failed.Add(1)
				fmt.Println(b.name, err)
			}
		})
		if i%10 == 0 && i < *count {
			fmt.Printf("Starting viewer %d of %d…\n", i, *count)
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
	all := make(chan struct{})
	go func() { wg.Wait(); close(all) }()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	s.print()
	for {
		select {
		case <-ticker.C:
			s.print()
		case <-all:
			s.print()
			if ctx.Err() != nil {
				fmt.Println("Stopped:", ctx.Err())
				return nil
			}
			if s.failed.Load() > 0 {
				return errors.New("some viewers failed to complete")
			}
			fmt.Printf("Raid complete. %d guests finished. %d received a pawn. Check the host diagnostics CSV for game and relay timings.\n", s.finished.Load(), s.assigned.Load())
			return nil
		}
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
