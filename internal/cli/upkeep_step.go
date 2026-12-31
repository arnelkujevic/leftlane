package cli

type ticketState uint8

const (
	ticketStart ticketState = iota
	ticketSelecting
	ticketWriting
	ticketCommitting
	ticketChecking
	ticketPublishing
	ticketDone
)

type ticketEvent uint8

const (
	ticketBegin ticketEvent = iota
	ticketSelected
	ticketAnswer
	ticketNoChanges
	ticketCommitted
	ticketVerified
	ticketPublished
)

type ticketEffect uint8

const (
	effectSelect ticketEffect = iota
	effectWrite
	effectCommit
	effectJudge
	effectPublish
)

func step(state ticketState, event ticketEvent) (ticketState, []ticketEffect, bool) {
	switch event {
	case ticketBegin:
		return advance(state, ticketStart, ticketSelecting, effectSelect)
	case ticketSelected:
		return advance(state, ticketSelecting, ticketWriting, effectWrite)
	case ticketAnswer:
		return advance(state, ticketWriting, ticketCommitting, effectCommit)
	case ticketNoChanges:
		return advance(state, ticketCommitting, ticketDone)
	case ticketCommitted:
		return advance(state, ticketCommitting, ticketChecking, effectJudge)
	case ticketVerified:
		return advance(state, ticketChecking, ticketPublishing, effectPublish)
	case ticketPublished:
		return advance(state, ticketPublishing, ticketDone)
	}
	return state, nil, false
}

func advance(state, from, to ticketState, effects ...ticketEffect) (ticketState, []ticketEffect, bool) {
	if state != from {
		return state, nil, false
	}
	return to, effects, true
}
