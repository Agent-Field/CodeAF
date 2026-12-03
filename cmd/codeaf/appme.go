package main

import (
	"context"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
)

// appGitHubLink says who the profile's token belongs to; tests replace it so
// none reaches GitHub.
var appGitHubLink = factorygithub.Link

// appMeFresh is how long a me.get answer stands before GitHub is asked again.
const appMeFresh = time.Minute

var appMeCache struct {
	sync.Mutex
	profile string
	at      time.Time
	me      appwire.Me
}

// Me is who this computer reaches GitHub as: the same token, found the same
// way, as the local factory reads GitHub with, so a Personal window names its
// own sources by the handle a factory would. No token is an empty answer; a
// token GitHub refuses is an error.
func (b *appBackend) Me() (appwire.Me, error) {
	profile := b.profileDir
	if profile == "" {
		profile = config.ProfileDir()
	}
	now := time.Now()
	if me, fresh := appMeCached(profile, now); fresh {
		return me, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	link, err := appGitHubLink(ctx, profile)
	if err != nil {
		return appwire.Me{}, appwire.Errorf(appwire.CodeUnreachable, "GitHub could not say whose this computer's token is")
	}
	me := appwire.Me{Handle: factory.NormalizeHandle(link.Login)}
	if me.Handle != "" {
		me.Via = link.Via
	}
	appMeKeep(profile, now, me)
	return me, nil
}

// appMeCached is the kept me.get answer for profile, and whether it still
// stands at now. The lock is released from a defer so a panic a guard absorbs
// cannot leave the cache locked.
func appMeCached(profile string, now time.Time) (appwire.Me, bool) {
	appMeCache.Lock()
	defer appMeCache.Unlock()
	if appMeCache.profile == profile && !appMeCache.at.IsZero() && now.Sub(appMeCache.at) < appMeFresh {
		return appMeCache.me, true
	}
	return appwire.Me{}, false
}

// appMeKeep remembers me as profile's answer as of now.
func appMeKeep(profile string, now time.Time, me appwire.Me) {
	appMeCache.Lock()
	defer appMeCache.Unlock()
	appMeCache.profile, appMeCache.at, appMeCache.me = profile, now, me
}
