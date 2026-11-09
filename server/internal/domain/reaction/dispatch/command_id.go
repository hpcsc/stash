package dispatch

import (
	"github.com/google/uuid"
	"github.com/hpcsc/stash/internal/domain"
)

func CommandIDFor(reactionName string, event *domain.Event) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(reactionName+"/"+event.ID))
}

func CommandIDForTarget(reactionName string, event *domain.Event, target string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(reactionName+"/"+event.ID+"/"+target))
}

func CommandFor[P any](reactionName string, event *domain.Event, payload P) domain.Command[P] {
	caused := event.CausedMetadata()
	return domain.Command[P]{
		ID:            CommandIDFor(reactionName, event),
		CorrelationID: caused.CorrelationID,
		CausationID:   caused.CausationID,
		Payload:       payload,
	}
}

func CommandForTarget[P any](reactionName string, event *domain.Event, target string, payload P) domain.Command[P] {
	caused := event.CausedMetadata()
	return domain.Command[P]{
		ID:            CommandIDForTarget(reactionName, event, target),
		CorrelationID: caused.CorrelationID,
		CausationID:   caused.CausationID,
		Payload:       payload,
	}
}

func CauseFor(reactionName string, event *domain.Event) domain.Cause {
	caused := event.CausedMetadata()
	return domain.Cause{
		CommandID:     CommandIDFor(reactionName, event),
		CorrelationID: caused.CorrelationID,
		CausationID:   caused.CausationID,
	}
}

func CauseForTarget(reactionName string, event *domain.Event, target string) domain.Cause {
	caused := event.CausedMetadata()
	return domain.Cause{
		CommandID:     CommandIDForTarget(reactionName, event, target),
		CorrelationID: caused.CorrelationID,
		CausationID:   caused.CausationID,
	}
}