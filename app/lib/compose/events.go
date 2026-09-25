package compose

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/docker/compose/v2/pkg/api"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
)

type DockerComposeEvent struct {
	Action     string     `json:"action"`
	Service    string     `json:"service"`
	attributes `json:"attributes"` // embedded struct
	Time       string     `json:"time"`
	ID         string     `json:"id"`
	Type       string     `json:"type"` // "container", "image", "builder"
}

type attributes struct {
	Name    string  `json:"name"`
	Current int64   `json:"current,omitempty"`
	Total   int64   `json:"total,omitempty"`
	Percent float64 `json:"percent,omitempty"`
}

type Attributes = attributes

// eventBus manages in-memory event distribution keyed by project
type eventBus struct {
	mu          sync.RWMutex
	subscribers map[string]map[chan DockerComposeEvent]struct{}
}

var globalEventBus = &eventBus{
	subscribers: make(map[string]map[chan DockerComposeEvent]struct{}),
}

func (b *eventBus) Subscribe(projectRef string, ch chan DockerComposeEvent) func() {
	b.mu.Lock()
	defer b.mu.Unlock()

	keys := []string{projectRef}
	base := filepath.Base(projectRef)
	if base != "." && base != "/" && base != projectRef {
		keys = append(keys, base)
	}

	for _, k := range keys {
		if _, ok := b.subscribers[k]; !ok {
			b.subscribers[k] = make(map[chan DockerComposeEvent]struct{})
		}
		b.subscribers[k][ch] = struct{}{}
	}

	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()

		for _, k := range keys {
			if listeners, ok := b.subscribers[k]; ok {
				delete(listeners, ch)
				if len(listeners) == 0 {
					delete(b.subscribers, k)
				}
			}
		}
	}
}

func (b *eventBus) Publish(projectRef string, event DockerComposeEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	keys := []string{projectRef}
	base := filepath.Base(projectRef)
	if base != "." && base != "/" && base != projectRef {
		keys = append(keys, base)
	}

	targetChans := make(map[chan DockerComposeEvent]struct{})
	for _, k := range keys {
		if listeners, ok := b.subscribers[k]; ok {
			for ch := range listeners {
				targetChans[ch] = struct{}{}
			}
		}
	}

	for ch := range targetChans {
		select {
		case ch <- event:
		default:
			// Non-blocking send: if the subscriber's channel is full, drop to prevent blocking the caller
		}
	}
}

// PublishProjectEvent sends a custom DockerComposeEvent to all active EventStreams listeners for a project.
func PublishProjectEvent(projectRef string, event DockerComposeEvent) {
	if event.Time == "" {
		event.Time = time.Now().Format(time.RFC3339)
	}
	globalEventBus.Publish(projectRef, event)
}

// SubscribeProjectEvents registers a channel to receive internal events for a project.
// Returns an unsubscribe function that should be called when listening is finished.
func SubscribeProjectEvents(projectRef string, ch chan DockerComposeEvent) func() {
	return globalEventBus.Subscribe(projectRef, ch)
}

// RefreshProjectStatus triggers an updateStatus event for the project listeners.
func RefreshProjectStatus(projectRef string) {
	PublishProjectEvent(projectRef, DockerComposeEvent{
		Type:   "updateStatus",
		Action: "updateStatus",
		Time:   time.Now().Format(time.RFC3339),
	})
}

// NewImagePullEvent creates an image pull progress or status event.
func NewImagePullEvent(service, imageName, action string, current, total int64, percent float64) DockerComposeEvent {
	return DockerComposeEvent{
		Type:    "image",
		Action:  action,
		Service: service,
		Time:    time.Now().Format(time.RFC3339),
		attributes: attributes{
			Name:    imageName,
			Current: current,
			Total:   total,
			Percent: percent,
		},
	}
}

// NewBuildEvent creates a build progress or status event.
func NewBuildEvent(service, action, step string) DockerComposeEvent {
	return DockerComposeEvent{
		Type:    "builder",
		Action:  action,
		Service: service,
		Time:    time.Now().Format(time.RFC3339),
		attributes: attributes{
			Name: step,
		},
	}
}

func EventStreams(projectDir string) (chan DockerComposeEvent, func(), error) {
	ctx := context.Background()
	project, err := LoadProject(ctx, projectDir)
	if err != nil {
		return nil, nil, err
	}

	ch := make(chan DockerComposeEvent, 100)
	cancelableContext, cancel := context.WithCancel(ctx)

	// 1. Subscribe to the internal event bus for this project (both by dir and by name)
	unsubDir := SubscribeProjectEvents(projectDir, ch)
	var unsubName func()
	if project.Name != "" && project.Name != projectDir {
		unsubName = SubscribeProjectEvents(project.Name, ch)
	}

	// 2. Listen to Compose container events via Docker Compose API
	go func() {
		_ = getAPI().Events(cancelableContext, project.Name, api.EventsOptions{
			Consumer: func(event api.Event) error {
				// ignore execs (presumed healthcheck), not an important docker event for us
				ignoredExecPrefixes := []string{"exec_create: ", "exec_start: ", "exec_die"} // these are common pattern for healthchecks
				for _, prefix := range ignoredExecPrefixes {
					if strings.HasPrefix(event.Status, prefix) {
						return nil
					}
				}

				dEvent := DockerComposeEvent{
					Action:  event.Status,
					Service: event.Service,
					attributes: attributes{
						Name: event.Attributes["name"],
					},
					Time: event.Timestamp.Format(time.RFC3339),
					ID:   event.Container,
					Type: "container",
				}

				select {
				case <-cancelableContext.Done():
					return nil
				case ch <- dEvent:
				}
				return nil
			},
		})
	}()

	// 3. Listen to image and builder events directly from Docker daemon
	if _dockerClient != nil {
		go func() {
			imageToService := make(map[string]string)
			for _, svc := range project.Project.Services {
				if svc.Image != "" {
					imageToService[svc.Image] = svc.Name
					shortName := strings.TrimPrefix(svc.Image, "docker.io/library/")
					imageToService[shortName] = svc.Name
				}
				if svc.Build != nil {
					builtImage := project.Name + "-" + svc.Name
					imageToService[builtImage] = svc.Name
				}
			}

			filterArgs := filters.NewArgs()
			filterArgs.Add("type", string(events.ImageEventType))
			filterArgs.Add("type", string(events.BuilderEventType))

			eventMsgCh, errCh := _dockerClient.Events(cancelableContext, events.ListOptions{
				Filters: filterArgs,
			})

			for {
				select {
				case <-cancelableContext.Done():
					return
				case err := <-errCh:
					if err != nil {
						return
					}
				case msg := <-eventMsgCh:
					imageName := msg.Actor.Attributes["name"]
					if imageName == "" {
						imageName = msg.Actor.ID
					}

					serviceName, exists := imageToService[imageName]
					if !exists {
						if msg.Actor.Attributes["com.docker.compose.project"] == project.Name {
							serviceName = msg.Actor.Attributes["com.docker.compose.service"]
							exists = true
						}
					}

					if !exists {
						continue
					}

					dEvent := DockerComposeEvent{
						Type:    string(msg.Type),
						Action:  string(msg.Action),
						Service: serviceName,
						ID:      msg.Actor.ID,
						Time:    time.Unix(msg.Time, 0).Format(time.RFC3339),
						attributes: attributes{
							Name: imageName,
						},
					}

					select {
					case <-cancelableContext.Done():
						return
					case ch <- dEvent:
					}
				}
			}
		}()
	}

	cancelAll := func() {
		cancel()
		unsubDir()
		if unsubName != nil {
			unsubName()
		}
	}

	return ch, cancelAll, nil
}

