package server

import (
	"math"
	"sort"

	"github.com/rollwright/waas/internal/ui/store"
)

// Summary is the numbers for a set of deliveries.
type Summary struct {
	Total     int `json:"total"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Cancelled int `json:"cancelled"`
	// SuccessRate is Succeeded out of those that finished (not cancelled),
	// 0 to 1; 0 when none did.
	SuccessRate float64 `json:"success_rate"`
	// AvgDuration is the mean duration of successful deliveries, in seconds.
	AvgDuration float64 `json:"avg_duration_seconds"`
	// ByDay is each UTC day with a delivery, oldest first.
	ByDay []Day `json:"by_day"`
	// ByService is each service in each environment, most delivered first.
	ByService []Service `json:"by_service"`
}

// Day is one day's delivers.
type Day struct {
	Day       string `json:"day"` // YYYY-MM-DD
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	Cancelled int    `json:"cancelled"`
}

// Service is one service's delivers in one environment.
type Service struct {
	Environment string  `json:"environment"`
	Service     string  `json:"service"`
	Total       int     `json:"total"`
	Failed      int     `json:"failed"`
	AvgDuration float64 `json:"avg_duration_seconds"`
	// Last is the latest deliver, whatever its status.
	Last store.Record `json:"last"`
}

// Summarize counts recs, which are newest first.
func Summarize(recs []store.Record) Summary {
	s := Summary{ByDay: []Day{}, ByService: []Service{}}
	days := map[string]*Day{}
	services := map[[2]string]*Service{}
	var okSecs float64
	okBy := map[[2]string]float64{}
	okCount := map[[2]string]int{}
	for _, r := range recs {
		s.Total++
		key := r.At.UTC().Format("2006-01-02")
		d := days[key]
		if d == nil {
			d = &Day{Day: key}
			days[key] = d
		}
		place := [2]string{r.Environment, r.Service}
		svc := services[place]
		if svc == nil {
			svc = &Service{Environment: r.Environment, Service: r.Service, Last: r}
			services[place] = svc
		}
		svc.Total++
		switch r.Status {
		case "success":
			s.Succeeded++
			d.Succeeded++
			okSecs += float64(r.Duration)
			okBy[place] += float64(r.Duration)
			okCount[place]++
		case "failure":
			s.Failed++
			d.Failed++
			svc.Failed++
		default:
			s.Cancelled++
			d.Cancelled++
		}
	}
	if finished := s.Succeeded + s.Failed; finished > 0 {
		s.SuccessRate = round(float64(s.Succeeded) / float64(finished))
	}
	if s.Succeeded > 0 {
		s.AvgDuration = round(okSecs / float64(s.Succeeded))
	}
	for _, d := range days {
		s.ByDay = append(s.ByDay, *d)
	}
	sort.Slice(s.ByDay, func(i, j int) bool { return s.ByDay[i].Day < s.ByDay[j].Day })
	for place, svc := range services {
		if n := okCount[place]; n > 0 {
			svc.AvgDuration = round(okBy[place] / float64(n))
		}
		s.ByService = append(s.ByService, *svc)
	}
	sort.Slice(s.ByService, func(i, j int) bool {
		a, b := s.ByService[i], s.ByService[j]
		if a.Total != b.Total {
			return a.Total > b.Total
		}
		if a.Environment != b.Environment {
			return a.Environment < b.Environment
		}
		return a.Service < b.Service
	})
	return s
}

// round is v to two decimals.
func round(v float64) float64 { return math.Round(v*100) / 100 }
