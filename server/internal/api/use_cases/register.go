package use_cases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hpcsc/stash/internal/api"
	"github.com/hpcsc/stash/internal/api/google"
	"github.com/hpcsc/stash/internal/api/middleware"
	"github.com/hpcsc/stash/internal/api/route"
	"github.com/hpcsc/stash/internal/api/session"
	apiEvents "github.com/hpcsc/stash/internal/api/use_cases/events"
	apiIdentity "github.com/hpcsc/stash/internal/api/use_cases/identity"
	apiItem "github.com/hpcsc/stash/internal/api/use_cases/item"
	"github.com/hpcsc/stash/internal/api/use_cases/root"
	apiTag "github.com/hpcsc/stash/internal/api/use_cases/tag"
	"github.com/hpcsc/stash/internal/api/websocket"
	"github.com/hpcsc/stash/internal/domain"
	"github.com/hpcsc/stash/internal/domain/checkpoint"
	checkpointStore "github.com/hpcsc/stash/internal/domain/checkpoint/store"
	"github.com/hpcsc/stash/internal/domain/command"
	domainEvent "github.com/hpcsc/stash/internal/domain/event"
	"github.com/hpcsc/stash/internal/domain/event/registry"
	"github.com/hpcsc/stash/internal/domain/event/stream"
	"github.com/hpcsc/stash/internal/domain/event/subscription"
	"github.com/hpcsc/stash/internal/storage"
	coreUseCases "github.com/hpcsc/stash/internal/use_cases"
	"github.com/hpcsc/stash/internal/use_cases/item/event"
	"github.com/hpcsc/stash/internal/use_cases/item/items"
	tagEvent "github.com/hpcsc/stash/internal/use_cases/tag/event"
	"github.com/hpcsc/stash/internal/use_cases/tag/tags"
	trashEvent "github.com/hpcsc/stash/internal/use_cases/trash/event"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Register(router chi.Router, cfg *api.Config, pool *pgxpool.Pool, logger *slog.Logger) (func(), error) {
	if cfg.SessionSecret == "" {
		return nil, errors.New("SESSION_SECRET must be set")
	}
	if cfg.GoogleClientID == "" {
		return nil, errors.New("GOOGLE_CLIENT_ID must be set")
	}

	issuer := session.New([]byte(cfg.SessionSecret), session.DefaultTTL)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	googleVerifier, err := google.New(ctx, cfg.GoogleClientID)
	if err != nil {
		return nil, err
	}

	authMiddleware := middleware.NewAuthMiddleware(issuer)

	verifiers := map[string]apiIdentity.IDTokenVerifier{"google": googleVerifier}

	reg := registry.New()
	coreUseCases.RegisterEvents(reg)

	store, err := storage.New(ctx, cfg.Storage)
	if err != nil {
		return nil, fmt.Errorf("storage: %w", err)
	}

	wsHub := websocket.NewHub(logger)

	checkpoints := checkpointStore.NewPostgres(pool)

	subCtx, cancelSub := context.WithCancel(context.Background())
	go subscribeToPushEvents(subCtx, pool, reg, wsHub, checkpoints, logger)

	cleanup := func() {
		cancelSub()
		wsHub.Shutdown(context.Background())
	}

	var publicRoutes, protectedRoutes []*route.Route
	for _, r := range allRoutes(pool, issuer, verifiers, reg, wsHub, store, cfg.GoogleClientID, cfg.EventBrowserUserIDs, logger) {
		if r.IsPublic() {
			publicRoutes = append(publicRoutes, r)
		} else if r.IsProtected() {
			protectedRoutes = append(protectedRoutes, r)
		}
	}

	router.Route("/api", func(apiRouter chi.Router) {
		for _, r := range publicRoutes {
			apiRouter.MethodFunc(r.Method, r.Pattern, r.Handler)
			logger.Info(fmt.Sprintf("registered public route %s %s", r.Method, r.Pattern))
		}

		apiRouter.Group(func(protectedRouter chi.Router) {
			protectedRouter.Use(authMiddleware)

			for _, r := range protectedRoutes {
				protectedRouter.MethodFunc(r.Method, r.Pattern, r.Handler)
				logger.Info(fmt.Sprintf("registered protected route %s %s", r.Method, r.Pattern))
			}
		})
	})

	return cleanup, nil
}

func allRoutes(pool *pgxpool.Pool, issuer *session.Issuer, verifiers map[string]apiIdentity.IDTokenVerifier, reg *registry.OfEvents, wsHub *websocket.Hub, store storage.Storage, googleClientID string, eventBrowserUserIDs []string, logger *slog.Logger) []*route.Route {
	eventStream := stream.NewPostgres(pool, reg)
	bus := command.NewBus(command.WithHistory(eventStream))
	coreUseCases.RegisterHandlers(bus, eventStream)

	routables := []route.Routable{
		root.NewHandler(),
		apiIdentity.NewHandler(bus, verifiers, issuer, googleClientID, logger),
		apiItem.NewHandler(bus, items.NewQuery(pool), store, issuer),
		apiTag.NewHandler(bus, tags.NewQuery(pool)),
		websocket.NewHandler(wsHub, issuer, slog.Default()),
		apiEvents.NewHandler(apiEvents.NewQuery(pool), reg, issuer, eventBrowserUserIDs, logger),
	}

	var routes []*route.Route
	for _, r := range routables {
		routes = append(routes, r.Routes()...)
	}
	return routes
}

func subscribeToPushEvents(ctx context.Context, pool *pgxpool.Pool, reg *registry.OfEvents, hub *websocket.Hub, checkpoints checkpoint.Store, logger *slog.Logger) {
	sub := subscription.NewPostgres(pool, reg, logger, subscription.WithListenChannel(domainEvent.PushChannel))

	after, err := checkpoints.Get(ctx, "push-subscriber")
	if err != nil {
		logger.Error("failed to get push subscriber checkpoint", "error", err)
		return
	}
	if after == nil {
		after, err = sub.LastPosition(ctx)
		if err != nil {
			logger.Error("failed to get last position for push subscription", "error", err)
			return
		}
	}

	eventTypes := []string{
		event.NoteCaptured{}.EventType(),
		event.LinkCaptured{}.EventType(),
		event.ImageCaptured{}.EventType(),
		event.FileCaptured{}.EventType(),
		event.NoteEdited{}.EventType(),
		event.LinkMetadataFetched{}.EventType(),
		event.ThumbnailGenerated{}.EventType(),
		event.ItemKept{}.EventType(),
		event.ItemDropped{}.EventType(),
		event.ItemRestored{}.EventType(),
		event.ItemDeleted{}.EventType(),
		event.ItemTagged{}.EventType(),
		tagEvent.TagCreated{}.EventType(),
		tagEvent.TagRenamed{}.EventType(),
		trashEvent.TrashEmptied{}.EventType(),
	}
	events, err := sub.SubscribeToAll(ctx, after, eventTypes)
	if err != nil {
		logger.Error("failed to subscribe to push events", "error", err)
		return
	}

	for evt := range events {
		user, err := domain.UserOf(evt.StreamID)
		if err != nil {
			logger.Warn("skipping push event with no user stream", "stream", evt.StreamID, "error", err)
			continue
		}

		switch payload := evt.Payload.(type) {
		case *event.NoteCaptured:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-captured",
				Data: map[string]string{
					"id":   payload.ItemID.String(),
					"type": "note",
				},
			})
		case *event.LinkCaptured:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-captured",
				Data: map[string]string{
					"id":   payload.ItemID.String(),
					"type": "link",
					"url":  payload.URL,
				},
			})
		case *event.ImageCaptured:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-captured",
				Data: map[string]string{
					"id":      payload.ItemID.String(),
					"type":    "image",
					"fileRef": payload.FileRef,
				},
			})
		case *event.FileCaptured:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-captured",
				Data: map[string]string{
					"id":       payload.ItemID.String(),
					"type":     "file",
					"fileName": payload.FileName,
				},
			})
		case *event.NoteEdited:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "note-edited",
				Data: map[string]string{
					"id":       payload.ItemID.String(),
					"markdown": payload.Markdown,
				},
			})
		case *event.LinkMetadataFetched:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "link-metadata-fetched",
				Data: map[string]string{
					"id":          payload.ItemID.String(),
					"title":       payload.Title,
					"description": payload.Description,
				},
			})
		case *event.ThumbnailGenerated:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "thumbnail-generated",
				Data: map[string]string{
					"id":            payload.ItemID.String(),
					"thumbnailPath": payload.ThumbnailRef,
				},
			})
		case *event.ItemKept:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-kept",
				Data: map[string]string{"id": payload.ItemID.String()},
			})
		case *event.ItemDropped:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-dropped",
				Data: map[string]string{"id": payload.ItemID.String()},
			})
		case *event.ItemRestored:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-restored",
				Data: map[string]string{
					"id":         payload.ItemID.String(),
					"restoredTo": payload.RestoredTo,
				},
			})
		case *event.ItemDeleted:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-deleted",
				Data: map[string]string{"id": payload.ItemID.String()},
			})
		case *event.ItemTagged:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "item-tagged",
				Data: map[string]any{
					"id":     payload.ItemID.String(),
					"tagIds": uuidStrings(payload.TagIDs),
				},
			})
		case *tagEvent.TagCreated:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "tag-created",
				Data: map[string]string{
					"id":   payload.TagID.String(),
					"name": payload.Name,
				},
			})
		case *tagEvent.TagRenamed:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "tag-renamed",
				Data: map[string]string{
					"id":   payload.TagID.String(),
					"name": payload.Name,
				},
			})
		case *trashEvent.TrashEmptied:
			hub.Broadcast(context.Background(), user, websocket.Message{
				Type: "trash-emptied",
				Data: map[string]any{
					"itemIds": uuidStrings(payload.ItemIDs),
				},
			})
		}

		if err := checkpoints.Set(ctx, "push-subscriber", evt.Position); err != nil {
			logger.Warn("failed to save push subscriber checkpoint", "error", err)
		}
	}

	logger.Info("push event subscription stopped")
}

func uuidStrings(ids []uuid.UUID) []string {
	strs := make([]string, len(ids))
	for i, id := range ids {
		strs[i] = id.String()
	}
	return strs
}
