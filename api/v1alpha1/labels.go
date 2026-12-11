package v1alpha1

// Labels and annotations shared by all components. They are a contract:
// the operator writes them, service, authz, pool-scaler and the charts read them.
const (
	Prefix = "eduide.github.io/"

	// LabelManagedBy marks the objects the control plane creates; informers filter on it. The token Secrets of Git accounts do not carry it.
	LabelManagedBy      = "app.kubernetes.io/managed-by"
	LabelManagedByValue = "eduide"

	LabelComponent        = Prefix + "component" // session (IDE pod), workspace (PVC)
	ComponentSession      = "session"
	ComponentWorkspace    = "workspace"
	ComponentGitAccount   = "git-account"   // token Secret of a connected Git account (ADR 0023)
	ComponentGitApprovals = "git-approvals" // Secret with the repositories a user approved for one session (ADR 0023)
	LabelTemplate         = Prefix + "template"
	LabelPool             = Prefix + "pool"
	LabelSession          = Prefix + "session"
	LabelWorkspace        = Prefix + "workspace"
	LabelInstance         = Prefix + "instance"     // random, unguessable instance id; also the URL path segment
	LabelState            = Prefix + "state"        // StateIdle or StateClaimed on session pods
	LabelOwnerHash        = Prefix + "owner-hash"   // OwnerHash(owner), owner names are not label-safe
	LabelLaunchKey        = Prefix + "launch-key"   // idempotency key of a launch (G14)
	LabelRoute            = Prefix + "route"        // RouteSession on session HTTPRoutes, selected by the SecurityPolicy
	LabelGitProvider      = Prefix + "git-provider" // name of the configured Git provider on a git-account Secret
	LabelNodePool         = Prefix + "node-pool"    // value of the configured node pool label of the pod's placement
	StateIdle             = "idle"
	StateClaimed          = "claimed"
	RouteSession          = "session"

	AnnotationTraceparent    = Prefix + "traceparent"      // W3C trace context of the launch
	AnnotationSpecHash       = Prefix + "spec-hash"        // hash of template spec and agent image a pool pod was built from
	AnnotationGitLastUsed    = Prefix + "git-last-used"    // RFC 3339 time a session last used a git account, written at most once per 24h
	AnnotationGitRefreshLock = Prefix + "git-refresh-lock" // RFC 3339 time until which one replica refreshes the token
	AnnotationRetain         = Prefix + "retain"           // "true" on an IDEWorkspace cancels expiry (G19)
	// Announcement notices sent to a session, as "<id>:start" and "<id>:soon" separated by commas (ADR 0025).
	AnnotationAnnouncementsSent = Prefix + "announcements-sent"

	// Pool scaler annotations on IDEPool (G6).
	AnnotationScalerMode     = Prefix + "scaler-mode"
	AnnotationScalerOverride = Prefix + "scaler-override"

	// Instance token: header set by the HTTPRoute, checked by the agent (G4).
	InstanceTokenHeader = "X-EduIDE-Instance-Token" // #nosec G101 -- a header name, not a credential
	InstanceTokenKey    = "token"

	// Finalizer on IDESession so the operator can record workspace usage at the end (G19).
	SessionFinalizer = Prefix + "session"
)
