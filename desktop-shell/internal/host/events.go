package host

import "github.com/egoist/mygo"

// Package-level typed MyGo events. MyGo requires event names to be unique per
// process and declared once at package level.
var (
	OidcCallbackEvent      = mygo.NewEvent[OidcCallbackPayload]("oidc-callback")
	OidcCallbackErrorEvent = mygo.NewEvent[OidcCallbackErrorPayload]("oidc-callback-error")
	EdgeStartErrorEvent    = mygo.NewEvent[string]("edge-start-error")
	EdgeHealthEvent        = mygo.NewEvent[EdgeHealthPayload]("edge-health")
)

// EventSink receives events emitted by host services. The default sink
// broadcasts them to every trusted MyGo window; tests inject a recorder.
type EventSink func(name string, payload any)

// BroadcastEvent is the production event sink backed by MyGo's typed events.
func BroadcastEvent(name string, payload any) {
	switch name {
	case OidcCallbackEvent.Name():
		if p, ok := payload.(OidcCallbackPayload); ok {
			_ = OidcCallbackEvent.Broadcast(p)
		}
	case OidcCallbackErrorEvent.Name():
		if p, ok := payload.(OidcCallbackErrorPayload); ok {
			_ = OidcCallbackErrorEvent.Broadcast(p)
		}
	case EdgeStartErrorEvent.Name():
		if p, ok := payload.(string); ok {
			_ = EdgeStartErrorEvent.Broadcast(p)
		}
	case EdgeHealthEvent.Name():
		if p, ok := payload.(EdgeHealthPayload); ok {
			_ = EdgeHealthEvent.Broadcast(p)
		}
	}
}
