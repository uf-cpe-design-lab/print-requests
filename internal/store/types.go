package store

import (
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/form"
)

// Request statuses. A requester sees each one under a friendlier label.
const (
	StatusUnconfirmed = "unconfirmed" // waits for the requester to open the e-mailed link
	StatusSubmitted   = "submitted"   // on the board, not looked at yet
	StatusChanges     = "changes"     // staff asked the requester for a change
	StatusApproved    = "approved"    // staff accepted it; its parts wait for a bed
	StatusPrinting    = "printing"    // at least one of its parts is on a bed that started
	StatusReady       = "ready"       // every part printed and accepted; waits for pickup
	StatusPickedUp    = "picked_up"
	StatusCompleted   = "completed" // every part printed, with no pickup step
	StatusRejected    = "rejected"
	StatusCanceled    = "canceled"
)

// Statuses lists every request status in the order the board shows them.
var Statuses = []string{
	StatusUnconfirmed, StatusSubmitted, StatusChanges, StatusApproved, StatusPrinting,
	StatusReady, StatusPickedUp, StatusCompleted, StatusRejected, StatusCanceled,
}

// Part statuses.
const (
	PartWaiting  = "waiting"  // needs a bed
	PartPlanned  = "planned"  // on a bed that has not started
	PartPrinting = "printing" // on a bed that prints
	PartReview   = "review"   // its bed ended and staff have not checked it
	PartPrinted  = "printed"  // checked and accepted
	PartDropped  = "dropped"  // staff decided not to print it
)

// Bed statuses.
const (
	BedPrepared = "prepared" // has G-code and parts, waits for a printer
	BedSending  = "sending"  // the server is copying it to a printer
	BedPrinting = "printing"
	BedFinished = "finished" // ended; staff review the parts
	BedReviewed = "reviewed"
	BedArchived = "archived" // given up without printing
)

// Timeline entry kinds.
const (
	EntryStatus  = "status"
	EntryComment = "comment"
	EntryNote    = "note" // staff only
	EntrySystem  = "system"
)

// State is everything the module keeps, written to one file.
type State struct {
	Version   int                 `json:"version"`
	Next      int                 `json:"next"`
	Requests  map[string]*Request `json:"requests"`
	Beds      map[string]*Bed     `json:"beds"`
	Form      *form.Spec          `json:"form,omitempty"`    // nil until staff save one; the default applies
	Profile   *Profile            `json:"profile,omitempty"` // the uploaded PrusaSlicer profile for estimates
	Logins    map[string]*Token   `json:"logins"`            // sign-in links by the hash of their secret
	Sessions  map[string]*Token   `json:"sessions"`          // portal sessions by the hash of their secret
	Downloads map[string]*Token   `json:"downloads"`
	Seeded    bool                `json:"seeded"`
}

// Request is one person's ask for prints.
type Request struct {
	ID        string        `json:"id"`
	Number    int           `json:"number"`
	TrackHash string        `json:"track_hash"` // SHA-256 of the secret in the tracking link
	Email     string        `json:"email"`
	Name      string        `json:"name"`
	Group     string        `json:"group"` // the answers the form shows on the board, joined
	Title     string        `json:"title"`
	Status    string        `json:"status"`
	Options   Options       `json:"options"`
	Answers   []form.Answer `json:"answers,omitempty"` // the request questions, as asked
	Files     []File        `json:"files"`
	Parts     []Part        `json:"parts"`
	Estimate  *Estimate     `json:"estimate,omitempty"`
	Timeline  []Entry       `json:"timeline"`
	Assignee  string        `json:"assignee,omitempty"`
	// Thread is the Message-ID and subject of the first e-mail about the
	// request. Every later e-mail answers it, so they read as one thread.
	Thread        string    `json:"thread,omitempty"`
	ThreadSubject string    `json:"thread_subject,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Options are what the requester asked for the whole request.
type Options struct {
	Materials []string `json:"materials"`           // first choice, then backups, for every part without its own
	NeededBy  string   `json:"needed_by,omitempty"` // YYYY-MM-DD
	Notes     string   `json:"notes,omitempty"`
}

// PrintSettings are how the requester asked one file to be printed: the
// answers for all parts with the file's own laid over them.
type PrintSettings struct {
	Materials   []string      `json:"materials,omitempty"`    // first choice, then backups
	LayerHeight string        `json:"layer_height,omitempty"` // the option value, in mm
	Infill      string        `json:"infill,omitempty"`       // the option value, a percentage
	Supports    string        `json:"supports,omitempty"`     // form.Supports*
	Copies      int           `json:"copies"`
	Description string        `json:"description,omitempty"`
	Answers     []form.Answer `json:"answers,omitempty"` // every part question as read, built-ins included
	Own         bool          `json:"own,omitempty"`     // the requester changed something for this file
}

// File is one model the requester uploaded, or one staff attached.
type File struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Size     int64          `json:"size"`
	SHA256   string         `json:"sha256"`
	Path     string         `json:"path"` // relative to the data directory; never sent to a client
	AddedBy  string         `json:"added_by"`
	AddedAt  time.Time      `json:"added_at"`
	Replaced bool           `json:"replaced,omitempty"`
	Settings *PrintSettings `json:"settings,omitempty"` // nil for a file staff attached
	Estimate *Estimate      `json:"estimate,omitempty"` // of all its copies
}

// Part is one copy of one object to print.
type Part struct {
	ID     string `json:"id"`
	FileID string `json:"file_id,omitempty"`
	Name   string `json:"name"`
	Copy   int    `json:"copy"`
	Status string `json:"status"`
	BedID  string `json:"bed_id,omitempty"`
	Prints int    `json:"prints"` // how many beds it was on
	// Materials overrides the request's choices for this part: first choice,
	// then backups. Empty takes the request's.
	Materials []string `json:"materials,omitempty"`
	Note      string   `json:"note,omitempty"`
}

// Choices answers the materials a part accepts, in order: its own, its
// file's, then the request's.
func (r *Request) Choices(part *Part) []string {
	if len(part.Materials) > 0 {
		return part.Materials
	}

	if file, err := r.File(part.FileID); err == nil && file.Settings != nil && len(file.Settings.Materials) > 0 {
		return file.Settings.Materials
	}

	return r.Options.Materials
}

// Accepts says whether a part may print in material, and whether that is its
// first choice. No preference accepts anything.
func (r *Request) Accepts(part *Part, material string) (ok, first bool) {
	choices := r.Choices(part)
	for i, choice := range choices {
		if choice == material || choice == AnyMaterial {
			return true, i == 0
		}
	}

	return len(choices) == 0, false
}

// Estimate states.
const (
	EstimatePending     = "pending"
	EstimateDone        = "done"
	EstimateFailed      = "failed"
	EstimateManual      = "manual"      // staff typed it
	EstimateUnsupported = "unsupported" // a file the slicer cannot read, such as STEP
)

// Estimate is what slicing a file or the request said about it.
type Estimate struct {
	State   string    `json:"state"` // Estimate*
	Seconds int64     `json:"seconds,omitempty"`
	Grams   float64   `json:"grams,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at"`
}

// Entry is one line of a request's history.
type Entry struct {
	At     time.Time `json:"at"`
	Who    string    `json:"who"` // "requester", "system", or a Connect principal
	Kind   string    `json:"kind"`
	Text   string    `json:"text"`
	Status string    `json:"status,omitempty"`
}

// Public is whether the requester sees the entry.
func (e Entry) Public() bool { return e.Kind != EntryNote }

// Bed is one build plate of parts, sliced into one G-code file.
type Bed struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Material  string     `json:"material,omitempty"`
	Model     string     `json:"model,omitempty"` // printer model the G-code was sliced for
	Gcode     *GcodeFile `json:"gcode,omitempty"`
	Project   *Project   `json:"project,omitempty"` // the PrusaSlicer project of the bed
	Checks    []Check    `json:"checks,omitempty"`  // what the uploaded G-code and project do not agree on with the parts
	Parts     []BedPart  `json:"parts"`
	Device    string     `json:"device,omitempty"`
	JobID     string     `json:"job_id,omitempty"`
	Landing   string     `json:"landing,omitempty"` // the path on the printer
	Outcome   string     `json:"outcome,omitempty"`
	Objects   []Object   `json:"objects,omitempty"` // what the printer reported
	Note      string     `json:"note,omitempty"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	StartedBy string     `json:"started_by,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	ReviewBy  string     `json:"review_by,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Project is the PrusaSlicer project of a bed: the one the module wrote for
// it, or the one staff saved from PrusaSlicer and uploaded.
type Project struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Path      string    `json:"path,omitempty"` // relative to the data directory; never sent to a client
	Generated bool      `json:"generated"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
	// Names are the object names the module gave the parts, by
	// "<request id>/<part id>". The G-code's object labels repeat them.
	Names map[string]string `json:"names,omitempty"`
	// Skipped names the parts the module left out of the project, with why.
	Skipped []string `json:"skipped,omitempty"`
	// Outside names the parts that did not fit and stand beside the bed.
	Outside []string `json:"outside,omitempty"`
}

// GcodeFile is the prepared print of a bed.
type GcodeFile struct {
	Name    string   `json:"name"`
	Size    int64    `json:"size"`
	SHA256  string   `json:"sha256"`
	Path    string   `json:"path"` // relative to the data directory; never sent to a client
	Seconds int64    `json:"seconds,omitempty"`
	Grams   float64  `json:"grams,omitempty"`
	Labels  []string `json:"labels,omitempty"` // object names the slicer wrote
	// Objects are the objects with the number the printer cancels them by.
	Objects []GcodeObject `json:"objects,omitempty"`
	// Bed is the printable area's outline in millimetres, from the slicer.
	Bed [][2]float64 `json:"bed,omitempty"`
}

// Check is one finding about a bed's G-code or project against what its
// parts asked for. It warns; it never refuses an upload.
type Check struct {
	Level  string   `json:"level"`  // warning or info
	Source string   `json:"source"` // gcode or project
	Text   string   `json:"text"`
	Parts  []string `json:"parts,omitempty"` // the parts it names, as "#0001 lid #2"
}

// GcodeObject is one object of a bed's G-code and its number on the printer.
type GcodeObject struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Polygon is the object's outline on the bed in millimetres, when the
	// slicer wrote one.
	Polygon [][2]float64 `json:"polygon,omitempty"`
}

// BedPart ties a part of a request to a bed, and to the object the printer
// names it by.
type BedPart struct {
	RequestID string `json:"request_id"`
	PartID    string `json:"part_id"`
	Object    string `json:"object,omitempty"`
	Material  string `json:"material,omitempty"`
	Result    string `json:"result,omitempty"`    // printed or reprint after review; dropped or again when taken off a print
	Cancelled bool   `json:"cancelled,omitempty"` // staff cancelled its object on the printer
}

// Object is one object of a print as the printer reports it.
type Object struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Cancelled bool   `json:"cancelled"`
}

// AnyMaterial is the kept value of the choice that leaves the material to
// staff. People read the label the form gives it.
const AnyMaterial = "*"

// Profile is the PrusaSlicer configuration staff uploaded for estimates. The
// file itself is profile.ini in the data directory.
type Profile struct {
	Name    string    `json:"name"`
	Summary string    `json:"summary"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

// Token is a sign-in link, a portal session or a download link. The map key
// is the hash of its secret, so the file never holds a usable secret.
type Token struct {
	Email     string    `json:"email,omitempty"`
	RequestID string    `json:"request_id,omitempty"`
	FileID    string    `json:"file_id,omitempty"`
	BedID     string    `json:"bed_id,omitempty"` // a link to the PrusaSlicer project of a bed
	Expires   time.Time `json:"expires"`
}
