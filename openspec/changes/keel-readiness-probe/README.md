# keel-readiness-probe

Split liveness from readiness, cache readiness probes briefly behind a
singleflight, merge and parallelize the store probes, and make the probe cost
visible (issue #73).
