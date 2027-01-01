// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import "github.com/jmaslak/go-adhd-dash/internal/busy"

// lightWatch is the busy state a session's dashboard follows, to be woken
// when it changes.
type lightWatch struct {
	src    busy.Source
	stopFn func()
}

// follow watches src, calling wake at each change, in place of whatever it
// watched before; it does nothing if it watches src already. A source that
// cannot be watched is followed, but wakes nothing.
func (w *lightWatch) follow(src busy.Source, wake func()) {
	if src == w.src && src != nil {
		return
	}
	w.stop()
	w.src = src
	if ws, ok := src.(interface{ Watch(func()) func() }); ok {
		w.stopFn = ws.Watch(wake)
	}
}

// stop stops watching.
func (w *lightWatch) stop() {
	if w.stopFn != nil {
		w.stopFn()
	}
	w.src, w.stopFn = nil, nil
}

// differs reports whether the state followed now shows otherwise than drawn.
func (w *lightWatch) differs(drawn busy.Status) bool {
	if w.src == nil {
		return false
	}
	s := w.src.Status()
	return s.Light != drawn.Light || s.Enabled != drawn.Enabled
}
