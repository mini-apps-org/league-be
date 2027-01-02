package schedules

import (
	"math/rand/v2"
	"slices"
)

const (
	generateAttempts = 200
	maxSideRun       = 2 // most home or away nights in a row before it counts against a schedule

	// Penalties for giving a team the home side; the side with the lower total hosts.
	longRunPenalty     = 100
	venueFullPenalty   = 60
	sameHostPenalty    = 15
	sideBalancePenalty = 10

	repeatedByePenalty = 4

	circleByeTeamMarker = "" // the team that whoever is paired with it sits out
)

// plannedMatch is one match, or a bye for HomeTeamID when AwayTeamID is "".
type plannedMatch struct {
	WeekNo     int
	HomeTeamID string
	AwayTeamID string
}

func (m plannedMatch) isBye() bool { return m.AwayTeamID == "" }

type generatorTeam struct {
	ID            string
	VenueID       string // "": no venue
	VenueCapacity int    // matches the venue takes per night; 0: no limit
}

type generatorParams struct {
	Teams       []generatorTeam
	FirstWeekNo int
	WeekCount   int
	// History is the weeks before FirstWeekNo, in week order. Its pairings, byes and sides carry
	// over; teams no longer in Teams are ignored.
	History []plannedMatch
	Seed    int64
}

// scheduleScore ranks an attempt; compared field by field, the lower is better.
type scheduleScore [5]int

// generateMatches plans one match or bye per team per week. It is pure: the same params always
// give the same schedule, which is what lets a preview be repeated exactly.
func generateMatches(params generatorParams) []plannedMatch {
	if len(params.Teams) < 2 {
		return nil
	}

	var (
		best      []plannedMatch
		bestScore scheduleScore
	)
	for attempt := range generateAttempts {
		random := rand.New(rand.NewPCG(uint64(params.Seed), uint64(attempt))) //nolint:gosec // G404: a repeatable shuffle, not a secret
		planner := newSchedulePlanner(params.Teams, params.History)
		matches := planner.plan(params, random)
		if score := planner.score(); best == nil || slices.Compare(score[:], bestScore[:]) < 0 {
			best, bestScore = matches, score
		}
	}
	return best
}

type teamPair [2]string

func newTeamPair(first, second string) teamPair {
	if first > second {
		first, second = second, first
	}
	return teamPair{first, second}
}

// schedulePlanner holds the running counts of one attempt.
type schedulePlanner struct {
	teams         map[string]generatorTeam
	meetings      map[teamPair]int
	lastHost      map[teamPair]string
	byes          map[string]int
	balance       map[string]int // home nights minus away nights
	run           map[string]int // current run: positive at home, negative away, 0 after a bye
	overCapacity  int
	longRunNights int
}

func newSchedulePlanner(teams []generatorTeam, history []plannedMatch) *schedulePlanner {
	planner := &schedulePlanner{
		teams:    make(map[string]generatorTeam, len(teams)),
		meetings: map[teamPair]int{},
		lastHost: map[teamPair]string{},
		byes:     make(map[string]int, len(teams)),
		balance:  make(map[string]int, len(teams)),
		run:      make(map[string]int, len(teams)),
	}
	for _, team := range teams {
		planner.teams[team.ID] = team
	}
	for i, first := range teams {
		for _, second := range teams[i+1:] {
			planner.meetings[newTeamPair(first.ID, second.ID)] = 0
		}
	}
	for _, match := range history {
		planner.record(match)
	}
	planner.longRunNights = 0
	return planner
}

func (p *schedulePlanner) record(match plannedMatch) {
	if match.isBye() {
		if _, ok := p.teams[match.HomeTeamID]; ok {
			p.byes[match.HomeTeamID]++
			p.run[match.HomeTeamID] = 0
		}
		return
	}

	pair := newTeamPair(match.HomeTeamID, match.AwayTeamID)
	if _, ok := p.meetings[pair]; ok {
		p.meetings[pair]++
		p.lastHost[pair] = match.HomeTeamID
	}
	p.recordSide(match.HomeTeamID, 1)
	p.recordSide(match.AwayTeamID, -1)
}

func (p *schedulePlanner) recordSide(teamID string, side int) {
	if _, ok := p.teams[teamID]; !ok {
		return
	}
	p.balance[teamID] += side
	p.run[teamID] = extendRun(p.run[teamID], side)
	if isLongRun(p.run[teamID]) {
		p.longRunNights++
	}
}

func extendRun(run, side int) int {
	if run*side > 0 {
		return run + side
	}
	return side
}

func isLongRun(run int) bool {
	return run > maxSideRun || run < -maxSideRun
}

func (p *schedulePlanner) plan(params generatorParams, random *rand.Rand) []plannedMatch {
	teamIDs := make([]string, 0, len(params.Teams)+1)
	for _, team := range params.Teams {
		teamIDs = append(teamIDs, team.ID)
	}
	random.Shuffle(len(teamIDs), func(i, j int) { teamIDs[i], teamIDs[j] = teamIDs[j], teamIDs[i] })
	if len(teamIDs)%2 == 1 {
		teamIDs = append(teamIDs, circleByeTeamMarker)
	}
	rounds := circleRounds(teamIDs)

	var (
		matches []plannedMatch
		pool    [][]teamPair
	)
	for week := range params.WeekCount {
		// Every round is used once before any repeats, so pairs meet, and teams sit out, equally
		// often to within one.
		if len(pool) == 0 {
			pool = slices.Clone(rounds)
			random.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
		}
		index := p.cheapestRound(pool)
		round := pool[index]
		pool = slices.Delete(pool, index, index+1)

		hosted := map[string]int{} // matches per venue this night
		for _, pair := range round {
			match := p.assignSides(pair, hosted)
			match.WeekNo = params.FirstWeekNo + week
			if !match.isBye() {
				p.recordVenue(match.HomeTeamID, hosted)
			}
			p.record(match)
			matches = append(matches, match)
		}
	}
	return matches
}

// circleRounds is the circle method: with an even number of entries, n-1 rounds in which every
// pair meets exactly once.
func circleRounds(teamIDs []string) [][]teamPair {
	circle := slices.Clone(teamIDs)
	last := len(circle) - 1
	rounds := make([][]teamPair, 0, last)
	for range last {
		round := make([]teamPair, 0, len(circle)/2)
		for i := range len(circle) / 2 {
			round = append(round, teamPair{circle[i], circle[last-i]})
		}
		rounds = append(rounds, round)

		moved := circle[last]
		copy(circle[2:], circle[1:last])
		circle[1] = moved
	}
	return rounds
}

func (p *schedulePlanner) cheapestRound(pool [][]teamPair) int {
	best, bestCost := 0, -1
	for index, round := range pool {
		cost := 0
		for _, pair := range round {
			switch circleByeTeamMarker {
			case pair[0]:
				cost += repeatedByePenalty * p.byes[pair[1]] * p.byes[pair[1]]
			case pair[1]:
				cost += repeatedByePenalty * p.byes[pair[0]] * p.byes[pair[0]]
			default:
				meetings := p.meetings[newTeamPair(pair[0], pair[1])]
				cost += meetings * meetings
			}
		}
		if bestCost < 0 || cost < bestCost {
			best, bestCost = index, cost
		}
	}
	return best
}

func (p *schedulePlanner) assignSides(pair teamPair, hosted map[string]int) plannedMatch {
	switch circleByeTeamMarker {
	case pair[0]:
		return plannedMatch{HomeTeamID: pair[1]}
	case pair[1]:
		return plannedMatch{HomeTeamID: pair[0]}
	}
	if p.homePenalty(pair[1], pair[0], hosted) < p.homePenalty(pair[0], pair[1], hosted) {
		return plannedMatch{HomeTeamID: pair[1], AwayTeamID: pair[0]}
	}
	return plannedMatch{HomeTeamID: pair[0], AwayTeamID: pair[1]}
}

func (p *schedulePlanner) homePenalty(home, away string, hosted map[string]int) int {
	penalty := sideBalancePenalty * (p.balance[home] - p.balance[away])
	if isLongRun(extendRun(p.run[home], 1)) || isLongRun(extendRun(p.run[away], -1)) {
		penalty += longRunPenalty
	}
	if team := p.teams[home]; team.VenueID != "" && team.VenueCapacity > 0 && hosted[team.VenueID] >= team.VenueCapacity {
		penalty += venueFullPenalty
	}
	if p.lastHost[newTeamPair(home, away)] == home {
		penalty += sameHostPenalty
	}
	return penalty
}

func (p *schedulePlanner) recordVenue(homeTeamID string, hosted map[string]int) {
	team := p.teams[homeTeamID]
	if team.VenueID == "" {
		return
	}
	hosted[team.VenueID]++
	if team.VenueCapacity > 0 && hosted[team.VenueID] > team.VenueCapacity {
		p.overCapacity++
	}
}

func (p *schedulePlanner) score() scheduleScore {
	var minMeetings, maxMeetings, minByes, maxByes, maxBalance int
	first := true
	for _, count := range p.meetings {
		if first {
			minMeetings, maxMeetings, first = count, count, false
		}
		minMeetings, maxMeetings = min(minMeetings, count), max(maxMeetings, count)
	}
	first = true
	for teamID := range p.teams {
		byes := p.byes[teamID]
		if first {
			minByes, maxByes, first = byes, byes, false
		}
		minByes, maxByes = min(minByes, byes), max(maxByes, byes)
		maxBalance = max(maxBalance, p.balance[teamID], -p.balance[teamID])
	}
	return scheduleScore{p.overCapacity, p.longRunNights, maxMeetings - minMeetings, maxByes - minByes, maxBalance}
}
