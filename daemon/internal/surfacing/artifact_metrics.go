package surfacing

// ArtifactSurfacedRecorder abstracts the edge_artifacts_surfaced_total counter
// so surfacing stays decoupled from the concrete metrics package. Nil-safe.
type ArtifactSurfacedRecorder interface {
	RecordArtifactSurfaced(kind string)
}
