package main

import (
	"fmt"
	"sync"
)

type serviceLifecycleState uint8

const (
	serviceUnloaded serviceLifecycleState = iota
	serviceWaitingAdBlock
	serviceActive
	serviceSuspended
	serviceCrashed
)

func (s serviceLifecycleState) String() string {
	switch s {
	case serviceUnloaded:
		return "unloaded"
	case serviceWaitingAdBlock:
		return "waiting_adblock"
	case serviceActive:
		return "active"
	case serviceSuspended:
		return "suspended"
	case serviceCrashed:
		return "crashed"
	default:
		return fmt.Sprintf("unknown(%d)", s)
	}
}

type serviceLifecycleEvent uint8

const (
	eventAdBlockWaitStarted serviceLifecycleEvent = iota
	eventWebViewCreated
	eventServiceSuspended
	eventServiceResumed
	eventRendererExited
	eventServiceUnloaded
)

func (e serviceLifecycleEvent) String() string {
	switch e {
	case eventAdBlockWaitStarted:
		return "adblock_wait_started"
	case eventWebViewCreated:
		return "webview_created"
	case eventServiceSuspended:
		return "service_suspended"
	case eventServiceResumed:
		return "service_resumed"
	case eventRendererExited:
		return "renderer_exited"
	case eventServiceUnloaded:
		return "service_unloaded"
	default:
		return fmt.Sprintf("unknown(%d)", e)
	}
}

func transitionServiceState(cur serviceLifecycleState, ev serviceLifecycleEvent) (serviceLifecycleState, error) {
	switch cur {
	case serviceUnloaded:
		switch ev {
		case eventAdBlockWaitStarted:
			return serviceWaitingAdBlock, nil
		case eventWebViewCreated:
			return serviceActive, nil
		case eventServiceUnloaded:
			return serviceUnloaded, nil
		}
	case serviceWaitingAdBlock:
		switch ev {
		case eventAdBlockWaitStarted:
			return serviceWaitingAdBlock, nil
		case eventWebViewCreated:
			return serviceActive, nil
		case eventServiceUnloaded:
			return serviceUnloaded, nil
		}
	case serviceActive:
		switch ev {
		case eventServiceSuspended:
			return serviceSuspended, nil
		case eventRendererExited:
			return serviceCrashed, nil
		case eventServiceUnloaded:
			return serviceUnloaded, nil
		}
	case serviceSuspended:
		switch ev {
		case eventServiceResumed:
			return serviceActive, nil
		case eventRendererExited:
			return serviceCrashed, nil
		case eventServiceUnloaded:
			return serviceUnloaded, nil
		}
	case serviceCrashed:
		switch ev {
		case eventAdBlockWaitStarted:
			return serviceWaitingAdBlock, nil
		case eventWebViewCreated:
			return serviceActive, nil
		case eventServiceUnloaded:
			return serviceUnloaded, nil
		}
	}
	return cur, fmt.Errorf("lifecycle: illegal transition %s on %s", cur, ev)
}

type serviceLifecycle struct {
	mu    sync.Mutex
	state serviceLifecycleState
}

func (l *serviceLifecycle) State() serviceLifecycleState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state
}

func (l *serviceLifecycle) TransitionTo(ev serviceLifecycleEvent) (serviceLifecycleState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	next, err := transitionServiceState(l.state, ev)
	if err != nil {
		return l.state, err
	}
	l.state = next
	return next, nil
}
