package main

/*
#include <stdlib.h>

typedef void (*meshsend_progress_cb)(const char *progress_json);

static inline void invoke_progress_cb(meshsend_progress_cb cb, const char *json) {
    if (cb != NULL) {
        cb(json);
    }
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/meshsend/meshsend/core"
)

type receivedText struct {
	ID         string `json:"id"`
	Sender     string `json:"sender"`
	Text       string `json:"text"`
	ReceivedAt string `json:"received_at"`
}

var (
	mu          sync.Mutex
	cfg         *core.Config
	cfgFilePath string
	registry    *core.PeerRegistry
	srv         *core.Server
	cancelFn    context.CancelFunc

	rxTextMu sync.Mutex
	rxTexts  []receivedText

	rxFileMu     sync.Mutex
	rxFileEvents []core.FileReceiveEvent

	sendMu     sync.Mutex
	sendCancel context.CancelFunc
)

//export meshsend_start
func meshsend_start(configPath *C.char, enableTailcat C.int) *C.char {
	mu.Lock()
	defer mu.Unlock()
	if srv != nil {
		return cJSON(map[string]any{
			"ok":           true,
			"addr":         srv.Addr(),
			"device_id":    cfg.DeviceID,
			"display_name": cfg.DisplayName,
			"output_dir":   cfg.OutputDir,
			"pin":          cfg.PIN,
			"cert_fp":      srv.CertFingerprint(),
			"tailcat_uri":  tailcatURIOrEmpty(cfg.TailcatAddr),
		})
	}
	path := ""
	if configPath != nil {
		path = C.GoString(configPath)
	}
	loaded, err := core.LoadConfig(path)
	if err != nil {
		return cError(err)
	}
	cfg = loaded
	cfgFilePath = path
	registry = core.NewPeerRegistry()
	srv = core.NewServer(cfg, func(req core.OfferRequest) (bool, string) {
		return true, ""
	})
	const maxQueuedEvents = 200
	srv.SetTextHandler(func(senderName, text string) {
		rxTextMu.Lock()
		if len(rxTexts) >= maxQueuedEvents {
			rxTexts = rxTexts[1:]
		}
		rxTexts = append(rxTexts, receivedText{
			ID:         core.NewUUIDv4(),
			Sender:     senderName,
			Text:       text,
			ReceivedAt: time.Now().Format(time.RFC3339),
		})
		rxTextMu.Unlock()
	})
	srv.SetFileEventHandler(func(ev core.FileReceiveEvent) {
		rxFileMu.Lock()
		if len(rxFileEvents) >= maxQueuedEvents {
			rxFileEvents = rxFileEvents[1:]
		}
		rxFileEvents = append(rxFileEvents, ev)
		rxFileMu.Unlock()
	})
	addr, err := srv.Start(fmt.Sprintf(":%d", cfg.ListenPort))
	if err != nil {
		srv = nil
		return cError(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancelFn = cancel

	if enableTailcat != 0 {
		if tcAddr, err := srv.StartTailcat(ctx); err == nil {
			cfg.TailcatAddr = tcAddr
		}
	}

	_ = core.StartMDNS(ctx, cfg, registry)
	refreshTailnet := func() {
		if peers, err := core.DiscoverTailnet(ctx, cfg.TailscaledSocket, cfg.ListenPort); err == nil {
			for _, p := range peers {
				registry.Upsert(p)
			}
		}
	}
	refreshTailnet()
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				refreshTailnet()
			}
		}
	}()
	return cJSON(map[string]any{
		"ok":           true,
		"addr":         addr,
		"device_id":    cfg.DeviceID,
		"display_name": cfg.DisplayName,
		"output_dir":   cfg.OutputDir,
		"pin":          cfg.PIN,
		"cert_fp":      srv.CertFingerprint(),
		"tailcat_uri":  tailcatURIOrEmpty(cfg.TailcatAddr),
	})
}

//export meshsend_stop
func meshsend_stop() {
	mu.Lock()
	defer mu.Unlock()
	if cancelFn != nil {
		cancelFn()
		cancelFn = nil
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Close(ctx)
		cancel()
		srv = nil
	}
}

//export meshsend_set_output_dir
func meshsend_set_output_dir(dir *C.char) *C.char {
	mu.Lock()
	defer mu.Unlock()
	if cfg == nil {
		return cError(fmt.Errorf("meshsend not started"))
	}
	cleanDir := strings.TrimSpace(C.GoString(dir))
	if cleanDir == "" {
		return cError(fmt.Errorf("download path cannot be empty"))
	}
	if err := os.MkdirAll(cleanDir, 0o755); err != nil {
		return cError(err)
	}
	cfg.OutputDir = cleanDir
	if err := core.SaveConfig(cfgFilePath, cfg); err != nil {
		return cError(err)
	}
	return cJSON(map[string]any{"ok": true, "output_dir": cfg.OutputDir})
}

//export meshsend_set_pin
func meshsend_set_pin(pin *C.char) *C.char {
	mu.Lock()
	defer mu.Unlock()
	if cfg == nil {
		return cError(fmt.Errorf("meshsend not started"))
	}
	cfg.PIN = strings.TrimSpace(C.GoString(pin))
	if err := core.SaveConfig(cfgFilePath, cfg); err != nil {
		return cError(err)
	}
	return cJSON(map[string]any{"ok": true, "pin": cfg.PIN})
}

//export meshsend_poll_received_text
func meshsend_poll_received_text() *C.char {
	rxTextMu.Lock()
	batch := rxTexts
	rxTexts = nil
	rxTextMu.Unlock()
	if len(batch) == 0 {
		return C.CString("[]")
	}
	return cJSON(batch)
}

//export meshsend_poll_file_events
func meshsend_poll_file_events() *C.char {
	rxFileMu.Lock()
	batch := rxFileEvents
	rxFileEvents = nil
	rxFileMu.Unlock()
	if len(batch) == 0 {
		return C.CString("[]")
	}
	return cJSON(batch)
}

//export meshsend_list_peers
func meshsend_list_peers() *C.char {
	mu.Lock()
	reg := registry
	mu.Unlock()
	if reg == nil {
		return C.CString("[]")
	}
	return cJSON(reg.List())
}

//export meshsend_cancel_send
func meshsend_cancel_send() {
	sendMu.Lock()
	c := sendCancel
	sendCancel = nil
	sendMu.Unlock()
	if c != nil {
		c()
	}
}

//export meshsend_send
func meshsend_send(sessionID *C.char, filesJSON *C.char, targetsJSON *C.char, pin *C.char, cb C.meshsend_progress_cb) *C.char {
	mu.Lock()
	curCfg := cfg
	mu.Unlock()
	if curCfg == nil {
		return cError(fmt.Errorf("meshsend not started"))
	}
	var files []string
	if err := json.Unmarshal([]byte(C.GoString(filesJSON)), &files); err != nil {
		return cError(err)
	}
	var targets []core.Peer
	if err := json.Unmarshal([]byte(C.GoString(targetsJSON)), &targets); err != nil {
		return cError(err)
	}
	var sessStr, pinStr string
	if sessionID != nil {
		sessStr = C.GoString(sessionID)
	}
	if pin != nil {
		pinStr = C.GoString(pin)
	}

	ctx, cancel := context.WithCancel(context.Background())
	sendMu.Lock()
	sendCancel = cancel
	sendMu.Unlock()
	defer func() {
		cancel()
		sendMu.Lock()
		sendCancel = nil
		sendMu.Unlock()
	}()

	opts := core.SendOptions{
		SessionID: sessStr,
		PIN:       pinStr,
		OnProgress: func(p core.Progress) {
			if cb == nil {
				return
			}
			// Receiver (Dart NativeCallable.listener) must free this string via meshsend_free_string.
			C.invoke_progress_cb(cb, cJSON(p))
		},
	}
	if err := core.SendFiles(ctx, curCfg, files, targets, opts); err != nil {
		return cError(err)
	}
	return C.CString(`{"ok":true}`)
}

//export meshsend_send_text
func meshsend_send_text(text *C.char, targetsJSON *C.char, pin *C.char) *C.char {
	mu.Lock()
	curCfg := cfg
	mu.Unlock()
	if curCfg == nil {
		return cError(fmt.Errorf("meshsend not started"))
	}
	var targets []core.Peer
	if err := json.Unmarshal([]byte(C.GoString(targetsJSON)), &targets); err != nil {
		return cError(err)
	}
	var pinStr string
	if pin != nil {
		pinStr = C.GoString(pin)
	}
	if err := core.SendText(context.Background(), curCfg, C.GoString(text), targets, core.SendOptions{PIN: pinStr}); err != nil {
		return cError(err)
	}
	return C.CString(`{"ok":true}`)
}

//export meshsend_free_string
func meshsend_free_string(s *C.char) {
	if s != nil {
		C.free(unsafe.Pointer(s))
	}
}

func tailcatURIOrEmpty(tc string) string {
	if tc == "" {
		return ""
	}
	return core.FormatTailcatURI(tc)
}

func cJSON(v any) *C.char {
	b, _ := json.Marshal(v)
	return C.CString(string(b))
}

func cError(err error) *C.char {
	return cJSON(map[string]any{"ok": false, "error": err.Error()})
}

func main() {}
