package app

import "github.com/riverqueue/river"

// featureSet collects the River work StartWorkers registers: workers and
// periodic jobs. Core work adds to it directly; each optional feature adds its
// own part, which a missing configuration leaves out.
type featureSet struct {
	workers  *river.Workers
	periodic []*river.PeriodicJob
}

func newFeatureSet() *featureSet {
	return &featureSet{workers: river.NewWorkers()}
}

func (f *featureSet) schedule(jobs ...*river.PeriodicJob) {
	f.periodic = append(f.periodic, jobs...)
}
