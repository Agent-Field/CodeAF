package appwire

// FeatureAfiOrderPauseRuns is announced in hello when afi.preferences.get and
// afi.preferences.set carry `pause_after_runs`: an order Afi wrote is switched
// off before its next run once that many of its newest finished runs failed or
// were turned down in a row.
const FeatureAfiOrderPauseRuns = "afi_order_pause_runs"
