package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// AnnouncementSpec is a message admins show on the landing page and, with ide, in sessions (U19, ADR 0025).
// startsAt and endsAt bound when the landing page shows it. The optional event window is the announced thing
// itself, such as a maintenance; it drives the banner tone and the IDE notices.
// +kubebuilder:validation:XValidation:rule="self.endsAt > self.startsAt",message="endsAt must be after startsAt"
// +kubebuilder:validation:XValidation:rule="timestamp(self.endsAt) - timestamp(self.startsAt) <= duration('720h')",message="the display window is at most 30 days"
// +kubebuilder:validation:XValidation:rule="has(self.eventStartsAt) == has(self.eventEndsAt)",message="eventStartsAt and eventEndsAt go together"
// +kubebuilder:validation:XValidation:rule="!has(self.eventStartsAt) || self.eventEndsAt > self.eventStartsAt",message="eventEndsAt must be after eventStartsAt"
// +kubebuilder:validation:XValidation:rule="!has(self.eventStartsAt) || self.eventStartsAt <= self.endsAt",message="eventStartsAt must not be after endsAt"
type AnnouncementSpec struct {
	// Message is plain text; newlines are allowed, other control characters are not. IDEs render notices as
	// Markdown, so the link syntax "](" is refused: a link text could name another site than its target.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1024
	// +kubebuilder:validation:XValidation:rule="!self.matches('[\\\\x00-\\\\x09\\\\x0b-\\\\x1f\\\\x7f]')",message="message must not contain control characters other than newline"
	// +kubebuilder:validation:XValidation:rule="self.trim() != ''",message="message must not be blank"
	// +kubebuilder:validation:XValidation:rule="!self.matches('[\\\\x{061c}\\\\x{200e}\\\\x{200f}\\\\x{202a}-\\\\x{202e}\\\\x{2066}-\\\\x{2069}]')",message="message must not contain bidirectional control characters"
	// +kubebuilder:validation:XValidation:rule="!self.contains('](')",message="message must not contain a Markdown link"
	Message string `json:"message"`
	// Link is an optional URL with the lowercase scheme http or https, a non-empty authority without credentials, and no whitespace.
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https?://[^\s@/?#]+([/?#]\S*)?$`
	// +optional
	Link string `json:"link,omitempty"`
	// +kubebuilder:validation:Format=date-time
	StartsAt metav1.Time `json:"startsAt"`
	// +kubebuilder:validation:Format=date-time
	EndsAt metav1.Time `json:"endsAt"`
	// +optional
	EventStartsAt *metav1.Time `json:"eventStartsAt,omitempty"`
	// +optional
	EventEndsAt *metav1.Time `json:"eventEndsAt,omitempty"`
	// IDE also sends the message as a notice to sessions.
	// +optional
	IDE bool `json:"ide,omitempty"`
	// Revision is set by the service. Raising it shows the banner again to visitors who dismissed it and
	// notifies sessions again.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=1
	Revision int32 `json:"revision"`
}

// AnnouncementAuthor is an admin and when they acted. Admins appear by name on purpose (ADR 0025).
type AnnouncementAuthor struct {
	Name string      `json:"name"`
	At   metav1.Time `json:"at"`
}

type AnnouncementStatus struct {
	// +optional
	CreatedBy *AnnouncementAuthor `json:"createdBy,omitempty"`
	// +optional
	UpdatedBy *AnnouncementAuthor `json:"updatedBy,omitempty"`
	// SentTo counts the sessions that exist now and got a notice for the current revision.
	// +optional
	SentTo int32 `json:"sentTo,omitempty"`
}

// Announcement is a message for the landing page and optionally for sessions.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=idea,categories=eduide
// +kubebuilder:printcolumn:name="Starts",type=date,JSONPath=`.spec.startsAt`
// +kubebuilder:printcolumn:name="Ends",type=date,JSONPath=`.spec.endsAt`
// +kubebuilder:printcolumn:name="IDE",type=boolean,JSONPath=`.spec.ide`
// +kubebuilder:printcolumn:name="Revision",type=integer,JSONPath=`.spec.revision`
type Announcement struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AnnouncementSpec   `json:"spec"`
	Status            AnnouncementStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true
type AnnouncementList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Announcement `json:"items"`
}

func init() { register(&Announcement{}, &AnnouncementList{}) }
