// Thresholds for the checks, ranking and display. They are variables, as in picr's route.go,
// warnings.go and norm.go, so a test can change one; nothing else here is mutable.

export const cfg = {
  // route.go
  manyDeliveries: 8,
  heavyLb: 50,
  redHeavyLb: 100,
  topRoutesMarked: 3,
  tieTolerance: 0.25, // dollars: closer than this, the shorter route ranks first
  requirePosted: true,

  // warnings.go
  duplicateMatches: 3,
  duplicatePayTolerance: 0.5,
  duplicateTimeToleranceMs: 5 * 60000,
  maxPlausibleMph: 65,
  minPlausibleMph: 5,
  minMinutesPerDelivery: 4,
  outlierFactor: 2,
  outlierMinRoutes: 4,
  maxItemsInCar: 60,
  maxCargoLb: 740,
  maxLengthIn: 89,
  netPerHourWarn: 14,
  netPerHourBad: 10,
  travelWarnKept: 0.7,
  travelBadKept: 0.5,
  maxAlertCells: 5,

  // norm.go
  deviationFence: 1.5,
  deviationMinRoutes: 4,

  // route_label.go
  maxOriginCells: 8,
  maxVendorCells: 12,
  minVendorCells: 4,
};
