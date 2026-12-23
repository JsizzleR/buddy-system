package harness

// Controller is a transport owner for one adapter-launched worker. The durable
// receipt is captured once; every callback closes over it. Disconnection is an
// unknown observation, never session end. The ledger remains the assignment
// body store and only an explicit worker retrieval may record body delivery.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/JsizzleR/buddy-system/internal/fence"
)

type Identity struct {
	Schema      string `json:"schema"`
	Harness     string `json:"harness"`
	SessionID   string `json:"session_id"`
	Incarnation string `json:"incarnation"`
}

func (i Identity) Valid() bool {
	return i.Schema == "buddy.lifecycle.v1" && (i.Harness == "codex" || i.Harness == "claude") && i.SessionID != "" && i.Incarnation != ""
}
func (i Identity) Same(j Identity) bool { return i.Valid() && i == j }

type Ledger interface {
	Begin(context.Context, string, string, string) (Identity, error)
	Event(context.Context, Identity, string) error
	Inspect(context.Context, Identity) (json.RawMessage, error)
	Queued(context.Context, Identity, int64) (bool, error)
	// Renew renews the captured incarnation's claims covering the paths a
	// completed native write named, and nothing else (D-078).
	Renew(context.Context, Identity, []string) (RenewResult, error)
}
type Saved struct {
	Schema   string   `json:"schema"`
	Identity Identity `json:"identity"`
	Launch   Launch   `json:"launch"`
	// Candidate is set when a qualification candidate (D-080) launched this
	// worker, so a resume in the other mode refuses instead of inheriting it.
	Candidate *QualificationCandidate `json:"qualification_candidate,omitempty"`
}
type Request struct {
	Schema    string            `json:"schema"`
	ID        string            `json:"id"`
	Operation string            `json:"operation"`
	Identity  Identity          `json:"identity"`
	MessageID int64             `json:"message_id,omitempty"`
	TurnID    string            `json:"turn_id,omitempty"`
	Approval  *ApprovalDecision `json:"approval,omitempty"`
}
type Receipt struct {
	Schema           string            `json:"schema"`
	RequestID        string            `json:"request_id,omitempty"`
	Operation        string            `json:"operation"`
	Identity         Identity          `json:"identity"`
	State            Observation       `json:"state"`
	Capabilities     Capabilities      `json:"capabilities,omitempty"`
	Delivery         *Delivery         `json:"wake_delivery,omitempty"`
	MessageID        int64             `json:"message_id,omitempty"`
	BodyDelivery     Observation       `json:"body_delivery"`
	Acknowledgment   Observation       `json:"acknowledgment"`
	Completion       Observation       `json:"completion"`
	PendingApproval  Observation       `json:"pending_approval"`
	Approvals        []Approval        `json:"approvals,omitempty"`
	NativeEvent      *Event            `json:"native_event,omitempty"`
	Ledger           json.RawMessage   `json:"ledger,omitempty"`
	Error            string            `json:"error,omitempty"`
	ApprovalResponse *ApprovalDecision `json:"approval_response,omitempty"`
	ApprovalDelivery *Observation      `json:"approval_delivery,omitempty"`
	TurnObservation  *TurnObservation  `json:"turn_observation,omitempty"`
	// Renewal is set only on a "renewal" receipt, which is journalled and
	// never written to the coordinator's stream (D-078).
	Renewal *RenewalObservation `json:"renewal,omitempty"`
	// QualificationCandidate is the bound candidate's sha256 on EVERY receipt
	// of a candidate adapter (D-080): a coordinator reading any one of them
	// can tell a qualification fixture from an admitted worker.
	QualificationCandidate string `json:"qualification_candidate,omitempty"`
}

// observeLedgerTimeout bounds each ledger call an Observe makes (F-30). Observe
// holds the controller lock across those calls, so an unbounded one (a wedged
// buddy child) used to wedge Handle, OperatorApprove and Close with it, and
// the adapter could not exit on stdin EOF. buddy's SQLite busy_timeout is
// 5 s, so a legitimately contended write may take that long; 10 s leaves
// room for process start and still bounds a wedged child. Close cancels a
// call in flight before it waits for the lock.
// A var only so that tests can write it (budgets_test.go); nothing in the binary does.
var observeLedgerTimeout = 10 * time.Second

// Approval presentation bounds (F-22). The summary follows the repo's 512-byte
// convention for a fenced description; the exact request on the one-shot event
// is capped so one Write of a large file cannot put megabytes of model text
// into the coordinator's context or the fsynced journal.
const (
	approvalSummaryCap     = 512
	approvalDetailExactCap = 16 << 10
)

type Controller struct {
	mu              sync.Mutex
	backend         Backend
	ledger          Ledger
	saved           Saved
	receiptPath     string
	journal         *os.File
	recorder        ownershipRecorder
	state           Observation
	approvals       map[string]Approval
	sent            map[int64]Delivery
	broken          error
	journalIdentity Identity
	approvalSent    map[string]bool
	claudeRecovery  claudeRecovery
	// observationGap is set when a native event for this worker could not be
	// recorded (F-11), and cleared only by an observation that establishes
	// the approval set (idle or ended). Until then no receipt says absent.
	observationGap string
	// unscopedGap is an observation_gap that names no turn (adapter-drops): a
	// request for another thread, one with no readable thread, or for a method
	// the adapter does not handle, left natively pending. An idle of OUR turn
	// says nothing about it, so only ended or disconnected clears it (Codex
	// design pass): cleared on idle, every later receipt said absent while
	// that request still waited.
	unscopedGap   string
	life          context.Context
	endLife       context.CancelFunc
	ledgerTimeout time.Duration
	closed        bool
	// launched is the authorization the running worker was spawned through:
	// it holds the canonical ownership record, close report included.
	launched *LaunchAuthorization
	// renewals carries completed-write observations from the backend's reader
	// (renewal.go). renewedAt paces them per path; now is the clock both use.
	renewals     *renewalMailbox
	renewedAt    map[string]time.Time
	now          func() time.Time
	renewStarted bool
}

func NewController(b Backend, l Ledger, receiptPath string) (*Controller, error) {
	if !filepath.IsAbs(receiptPath) {
		return nil, errors.New("receipt path must be absolute")
	}
	// No automatic directory creation: choose the private artifact destination
	// deliberately. Existing receipt files are never replaced by a fresh start.
	flags := os.O_RDWR | os.O_APPEND
	if _, err := os.Lstat(receiptPath); os.IsNotExist(err) {
		flags |= os.O_CREATE
	} else if err != nil {
		return nil, err
	}
	// Recreating a lost journal beside a saved identity would forget every
	// accepted/uncertain wake and approval. Recovery needs both artifacts.
	j, err := os.OpenFile(receiptPath+".events", flags, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(j.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		j.Close()
		return nil, ErrJournalOwned
	}
	// The flock is held from here through admission, refresh, intent, spawn
	// and the controller's lifetime (A-02): it is what serializes live
	// adapters on one receipt. The ownership record binds to this journal's
	// device and inode, so a record copied beside another receipt cannot
	// satisfy it, and an interrupted publication's .tmp is cleared now, under
	// the lock, before anything reads the record.
	journal, err := fileIdentity(j)
	if err != nil {
		j.Close()
		return nil, err
	}
	recorder := ownershipRecorder{receiptPath: receiptPath, journal: journal}
	recorder.removeStaleTemp()
	life, endLife := context.WithCancel(context.Background())
	c := &Controller{backend: b, ledger: l, receiptPath: receiptPath, journal: j, recorder: recorder, state: Observation{State: "unknown"}, approvals: map[string]Approval{}, sent: map[int64]Delivery{}, approvalSent: map[string]bool{},
		life: life, endLife: endLife, ledgerTimeout: observeLedgerTimeout,
		renewals: newRenewalMailbox(), renewedAt: map[string]time.Time{}, now: time.Now}
	// Attached before any launch, so no completion can precede its mailbox.
	if source, ok := b.(renewalSource); ok {
		source.observeRenewals(c.renewals)
	}
	dec := json.NewDecoder(j)
	for {
		var r Receipt
		err := dec.Decode(&r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			j.Close()
			endLife()
			return nil, fmt.Errorf("uncertain journal: %w", err)
		}
		if r.Schema != Schema || !r.Identity.Valid() || c.journalIdentity.Valid() && !c.journalIdentity.Same(r.Identity) {
			j.Close()
			endLife()
			return nil, errors.New("journal has incompatible captured identity")
		}
		c.journalIdentity = r.Identity
		if r.Identity.Harness == "claude" {
			c.claudeRecovery.observe(r)
		}
		if r.MessageID > 0 && r.Delivery != nil {
			if r.Delivery.State == "not_submitted" {
				// A durable definite refusal releases its own intent's
				// reservation (F-10), and only that: it must follow an open,
				// turn-less intent for the same message. Neither row may carry
				// native turn/result evidence: a contradictory refusal cannot
				// make an uncertain wake replayable (verification V-02).
				if prior, open := c.sent[r.MessageID]; !open || prior.State != "unknown" || prior.TurnID != "" || prior.ResultRef != "" || r.Delivery.TurnID != "" || r.Delivery.ResultRef != "" {
					j.Close()
					endLife()
					return nil, errors.New("journal records a not-submitted wake without its open intent")
				}
				delete(c.sent, r.MessageID)
			} else {
				c.sent[r.MessageID] = *r.Delivery
			}
		}
		if d := r.ApprovalResponse; d != nil {
			_, idErr := approvalIDKey(d.ID)
			if idErr != nil || d.NativeSessionID != r.Identity.SessionID || d.Decision != "allow" && d.Decision != "deny" {
				j.Close()
				endLife()
				return nil, errors.New("invalid journal approval ownership")
			}
			key := approvalKey(*d)
			c.approvalSent[key] = r.ApprovalDelivery == nil || r.ApprovalDelivery.State != "not_submitted"
		}
	}
	return c, nil
}

func (c *Controller) persist(r Receipt) error {
	if c.broken != nil {
		return c.broken
	}
	if err := json.NewEncoder(c.journal).Encode(r); err != nil {
		c.broken = err
		return err
	}
	if err := c.journal.Sync(); err != nil {
		c.broken = err
		return err
	}
	return nil
}
func (c *Controller) receipt(op string) Receipt {
	aps := make([]Approval, 0, len(c.approvals))
	for _, a := range c.approvals {
		aps = append(aps, a)
	}
	pending := Observation{State: "observed_absent"}
	if !c.saved.Identity.Valid() || c.state.State == "unknown" {
		pending.State = "unknown"
	}
	gap := c.observationGap
	if c.unscopedGap != "" {
		if gap != "" {
			gap += "; "
		}
		gap += c.unscopedGap
	}
	if gap != "" {
		pending = Observation{State: "unknown", Detail: gap}
	}
	if len(aps) > 0 {
		pending = Observation{State: "observed"}
		if gap != "" {
			pending.State = "unknown"
			pending.Detail = "the listed approvals are last observations and may be stale; the set may be incomplete: " + gap
		}
	}
	candidate := ""
	if q := ActiveQualificationCandidate(); q != nil {
		candidate = q.SHA256
	}
	return Receipt{Schema: Schema, QualificationCandidate: candidate, Operation: op, Identity: c.saved.Identity, State: c.state, Capabilities: c.backend.Capabilities(), BodyDelivery: Observation{State: "unknown"}, Acknowledgment: Observation{State: "unknown"}, Completion: Observation{State: "unknown"}, PendingApproval: pending, Approvals: aps}
}

// scoped ties a call to the controller's lifetime, so Close can end a native
// or ledger call that holds the lock instead of waiting behind it.
func (c *Controller) scoped(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.life, cancel)
	return ctx, func() { stop(); cancel() }
}

// ledgerScoped is scoped plus the per-call ledger bound Observe uses.
func (c *Controller) ledgerScoped(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, c.ledgerTimeout)
	stop := context.AfterFunc(c.life, cancel)
	return ctx, func() { stop(); cancel() }
}

func (c *Controller) Start(ctx context.Context, harness string, launch Launch, label string) (Receipt, error) {
	ctx, done := c.scoped(ctx)
	defer done()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.saved.Identity.Valid() {
		return c.receipt("start"), errors.New("worker already bound")
	}
	if c.journalIdentity.Valid() {
		return c.receipt("start"), errors.New("journal already records a registration; reconcile its original receipt, never begin again")
	}
	if _, err := os.Lstat(c.receiptPath); !os.IsNotExist(err) {
		return c.receipt("start"), errors.New("receipt exists or cannot be inspected; use resume with captured receipt")
	}
	// An ownership record with no receipt is an earlier attempt that spawned
	// (or intended to) and never published; its worker may live. The `.start`
	// intent normally refuses this first; this covers a `.start` removed by hand.
	if _, err := os.Lstat(c.recorder.path()); !os.IsNotExist(err) {
		return c.receipt("start"), fmt.Errorf("ownership record %s exists without a receipt: an earlier attempt's worker may live; reconcile it, never begin again over it", c.recorder.path())
	}
	// An unadmitted version is refused before the `.start` intent exists:
	// nothing was attempted, so nothing should be left for reconciliation.
	// The backend still binds the exact artifact by hash at launch (D-079).
	// The own-claim posture (D-235) is refused here too, not only by the
	// command line: a Codex warn would be silence, and a Claude warn is a
	// native output only its own tier's suite has seen. Before the intent, so
	// a refused posture leaves nothing to reconcile.
	if err := CheckOwnClaim(harness, launch.OwnClaim); err != nil {
		return c.receipt("start"), err
	}
	if p, ok := c.backend.(admissionPrecheck); ok {
		if err := p.precheck(launch, TierStart); err != nil {
			return c.receipt("start"), err
		}
		if launch.OwnClaimPosture() == OwnClaimWarn {
			if err := p.precheck(launch, TierOwnClaimWarn); err != nil {
				return c.receipt("start"), err
			}
		}
	}
	// A crash after native start or a committed Begin must leave a durable
	// barrier even before the lifecycle receipt can be published. An unresolved
	// intent requires human reconciliation, never a new native identity.
	intent, err := os.OpenFile(c.receiptPath+".start", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return c.receipt("start"), fmt.Errorf("unresolved start intent or unavailable artifact path: %w", err)
	}
	err = json.NewEncoder(intent).Encode(struct {
		Schema, Harness string
		Launch          Launch
	}{Schema, harness, launch})
	if err == nil {
		err = intent.Sync()
	}
	closeErr := intent.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = syncDirectory(c.receiptPath)
	}
	if err != nil {
		c.broken = err
		return c.receipt("start"), err
	}
	auth, err := c.authorize("start", nil)
	if err != nil {
		return c.receipt("start"), err
	}
	id, err := c.backend.Start(ctx, launch, auth)
	if err != nil {
		// An admission refusal (D-079) is decided before the file runs, and an
		// authorization never consumed means no worker child was ever created
		// through it. Then the `.start` barrier guards nothing: remove it, so
		// a refused artifact does not leave an intent the operator must clear
		// by hand. Any other failure keeps the barrier, as before.
		if AdmissionCode(err) != "" && auth.untouched() {
			if rmErr := os.Remove(c.receiptPath + ".start"); rmErr == nil {
				_ = syncDirectory(c.receiptPath)
			}
		}
		return c.receipt("start"), err
	}
	if !auth.Published() {
		// The assertion behind the guard: a backend that returned a worker
		// without spawning through its authorization left nothing a resume
		// could identify. Close it and fail.
		c.backend.Close()
		return c.receipt("start"), errors.New("backend returned a worker without a published ownership record; refusing to control a worker nothing recorded")
	}
	c.launched = auth
	identity, err := c.ledger.Begin(ctx, harness, id, label)
	if err != nil {
		c.backend.Close()
		return c.receipt("start"), fmt.Errorf("registration outcome may be uncertain; do not retry begin: %w", err)
	}
	if !identity.Valid() || identity.SessionID != id || identity.Harness != harness {
		c.backend.Close()
		return c.receipt("start"), errors.New("invalid lifecycle receipt; registration outcome uncertain")
	}
	c.saved = Saved{Schema: Schema, Identity: identity, Launch: launch, Candidate: ActiveQualificationCandidate()}
	f, err := os.OpenFile(c.receiptPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		err = json.NewEncoder(f).Encode(c.saved)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
	}
	if err != nil {
		c.broken = err
		c.backend.Close()
		return c.receipt("start"), fmt.Errorf("registration committed but receipt publication uncertain: %w", err)
	}
	if err = syncDirectory(c.receiptPath); err != nil {
		c.broken = err
		c.backend.Close()
		return c.receipt("start"), err
	}
	// The receipt is published: republish the spawned record for the same
	// attempt with the captured identity, BEFORE `.start` is removed, so a
	// crash anywhere in here leaves `.start` (refused) and never a
	// start-written record that admission would have to accept unidentified.
	if err = auth.bind(identity); err != nil {
		c.broken = err
		c.backend.Close()
		return c.receipt("start"), fmt.Errorf("receipt published but ownership record not bound to it: %w", err)
	}
	if err = os.Remove(c.receiptPath + ".start"); err == nil {
		err = syncDirectory(c.receiptPath)
	}
	if err != nil {
		c.broken = err
		c.backend.Close()
		return c.receipt("start"), err
	}
	c.state = Observation{State: "unknown", Detail: "registered; no native activity observation"}
	r := c.receipt("start")
	if err = c.persist(r); err == nil {
		c.startRenewals()
	}
	return r, err
}

func (c *Controller) Resume(ctx context.Context) (Receipt, error) {
	ctx, done := c.scoped(ctx)
	defer done()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.saved.Identity.Valid() {
		return c.receipt("resume"), errors.New("worker already bound")
	}
	saved, err := c.resumeAdmission()
	if err != nil {
		return c.receipt("resume"), err
	}
	if err = c.ledger.Event(ctx, saved.Identity, "refresh"); err != nil {
		return c.receipt("resume"), err
	}
	auth, err := c.authorize("resume", &saved.Identity)
	if err != nil {
		return c.receipt("resume"), err
	}
	id, err := c.backend.Resume(ctx, saved.Launch, saved.Identity.SessionID, auth)
	if err != nil {
		return c.receipt("resume"), err
	}
	if !auth.Published() {
		c.backend.Close()
		return c.receipt("resume"), errors.New("backend returned a worker without a published ownership record; refusing to control a worker nothing recorded")
	}
	c.launched = auth
	if id != saved.Identity.SessionID {
		c.backend.Close()
		return c.receipt("resume"), errors.New("native resume changed session id")
	}
	c.saved = saved
	c.state = Observation{State: "unknown", Detail: "resumed captured incarnation; pending native state unknown"}
	r := c.receipt("resume")
	if err = c.persist(r); err == nil {
		c.startRenewals()
	}
	return r, err
}

// resumeAdmission is every passive resume check, in order, with the lock
// held: the receipt, the `.start` intent, the journal's identity, Claude's
// terminal evidence, and then the ownership record and the processes it names
// (A-02). It writes nothing and signals nothing, so `--wait-prior` can re-run
// it until it admits; Resume runs it again under the lock before refreshing
// the ledger and minting the launch authorization.
func (c *Controller) resumeAdmission() (Saved, error) {
	if c.backend.Capabilities()["resume"].Support == "unsupported" {
		return Saved{}, errors.New("unsupported native resume")
	}
	b, err := os.ReadFile(c.receiptPath)
	if err != nil {
		return Saved{}, err
	}
	// DecodeSaved, not a plain Unmarshal: a receipt whose own_claim a plain
	// decode would read as off (null, "", a case-variant or second key) is
	// refused here as the hook refuses it on every call (D-235).
	saved, err := DecodeSaved(b)
	if err != nil || saved.Schema != Schema || !saved.Identity.Valid() {
		return Saved{}, errors.New("invalid captured receipt")
	}
	// The backend refuses a native session id outside the ledger's rule on
	// its reply, but resume would reach that reply only after refreshing the
	// ledger, publishing an ownership record, spawning the child and loading
	// the thread natively, every attempt (D-202). Refuse here, passively. A
	// worker an older adapter captured with such an id cannot be resumed by
	// this one: a compatibility refusal, recorded in D-202. Not in
	// Identity.Valid: that would refuse its whole journal at reload.
	if !fence.ValidSessionID(saved.Identity.SessionID) {
		return Saved{}, errors.New("captured native session id is outside the session-id rule (" + fence.SessionIDRule + "); this adapter cannot resume it (D-202)")
	}
	// Candidate and production never resume each other's workers (D-080).
	if err := sameCandidate(saved.Candidate, ActiveQualificationCandidate()); err != nil {
		return Saved{}, err
	}
	// The captured version must be admitted for resume by every record of it,
	// BEFORE the ledger is refreshed or anything is launched: a start-only
	// record (D-079) must never reach resume merely because its version is
	// recognized. The launch then binds the exact record by hash, and a
	// version other than the captured one is refused there (cross-version
	// resume stays refused).
	if err := CheckOwnClaim(saved.Identity.Harness, saved.Launch.OwnClaim); err != nil {
		return Saved{}, err
	}
	if p, ok := c.backend.(admissionPrecheck); ok {
		if err := p.precheck(saved.Launch, TierResume); err != nil {
			return Saved{}, err
		}
		// A warn worker resumes only where warn is earned, as it starts (D-235).
		if saved.Launch.OwnClaimPosture() == OwnClaimWarn {
			if err := p.precheck(saved.Launch, TierOwnClaimWarn); err != nil {
				return Saved{}, err
			}
		}
	}
	// An empty journal, or a start that never finished publishing, cannot
	// establish recovery state. Refuse before refreshing the ledger or starting
	// native control; uncertainty requires reconciliation of original artifacts.
	if _, err = os.Lstat(c.receiptPath + ".start"); !os.IsNotExist(err) {
		return Saved{}, errors.New("unresolved start intent or unavailable artifact path; reconcile before resume")
	}
	if !c.journalIdentity.Same(saved.Identity) {
		return Saved{}, errors.New("journal differs from captured lifecycle receipt")
	}
	if saved.Identity.Harness == "claude" && !c.claudeRecovery.resumable(c.sent, saved.Launch.HarnessVersion) {
		return Saved{}, errors.New("Claude resume requires journalled terminal results and idle; unfinished or uncertain recovery is unsupported")
	}
	rec, refusal := c.recorder.load(saved.Identity)
	if refusal != nil {
		return Saved{}, refusal
	}
	if refusal = classifyOwnership(rec, observeOwnership(rec)); refusal != nil {
		return Saved{}, refusal
	}
	return saved, nil
}

// authorize mints the single-use launch authorization for one attempt, with
// the lock and the journal flock held. The record it will publish is bound
// to this journal and receipt, names the identity when it is already known
// (resume), and carries this adapter's pid and start time.
func (c *Controller) authorize(operation string, identity *Identity) (*LaunchAuthorization, error) {
	attempt, err := newAttemptID()
	if err != nil {
		return nil, err
	}
	self, err := observeProcess(os.Getpid())
	if err != nil {
		return nil, fmt.Errorf("this adapter cannot pin itself, so it could not pin a worker either: %w", err)
	}
	return &LaunchAuthorization{rec: c.recorder, template: OwnershipRecord{Schema: OwnershipSchema, Attempt: attempt, Operation: operation,
		Journal: c.recorder.journal, Receipt: c.receiptPath, Identity: identity, Adapter: self}}, nil
}

// Handle accepts trusted coordinator control only. There is intentionally no
// assignment text or operator=true field. Approval responses use a different
// entry point, so a peer receipt cannot approve itself through this dispatcher.
func (c *Controller) Handle(ctx context.Context, q Request) (Receipt, error) {
	ctx, done := c.scoped(ctx)
	defer done()
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.receipt(q.Operation)
	r.RequestID = q.ID
	if q.Schema != Schema || !q.Identity.Same(c.saved.Identity) {
		return r, errors.New("captured identity or schema mismatch")
	}
	if c.broken != nil {
		return r, fmt.Errorf("journal unavailable: %w", c.broken)
	}
	// Validate the captured token before any native side effect. The
	// transaction belongs to Buddy; never replace a refused token with current.
	data, err := c.ledger.Inspect(ctx, c.saved.Identity)
	if err != nil {
		return r, err
	}
	r.Ledger = data
	switch q.Operation {
	case "inspect":
		obs, err := c.backend.Inspect(ctx, c.saved.Identity.SessionID)
		if err != nil {
			return r, err
		}
		r.State = obs
	case "reconcile":
		prior, ok := c.sent[q.MessageID]
		if !ok || q.MessageID <= 0 {
			return r, errors.New("reconcile requires a journalled Buddy wake message id")
		}
		if q.TurnID != "" && q.TurnID != prior.TurnID {
			return r, errors.New("reconcile turn differs from journalled wake")
		}
		r.MessageID = q.MessageID
		// Presented from here on, so an early error receipt is too; the
		// journal gets the exact delivery below.
		shown := presentDelivery(prior)
		r.Delivery = &shown
		obs := TurnObservation{NativeSessionID: c.saved.Identity.SessionID, TurnID: prior.TurnID,
			Status: Observation{State: "unknown", Detail: "wake has no recorded native turn; reconcile original artifacts; do not replay"}, Source: "transport_journal"}
		if prior.TurnID != "" {
			reader, ok := c.backend.(TurnReader)
			if !ok {
				return r, errors.New("native turn reconciliation unsupported for this harness")
			}
			obs, err = reader.ReadTurn(ctx, c.saved.Identity.SessionID, prior.TurnID)
			if err != nil {
				return r, err
			}
			if obs.NativeSessionID != c.saved.Identity.SessionID || obs.TurnID != prior.TurnID {
				return r, errors.New("native reconciliation differs from journalled worker or turn")
			}
		}
		// This read changes neither lifecycle nor deduplication. Even completed
		// native history cannot establish whether an assignment's effects landed.
		// The journal keeps the EXACT delivery: reload copies it into c.sent,
		// so a display copy persisted here would become the turn id the next
		// reconcile compares, and fail (D-202). Only the receipt returned is
		// presented.
		exact := r
		exact.Delivery, exact.TurnObservation = &prior, &obs
		shownObs := obs
		shownObs.TurnID = displayNativeID(obs.TurnID)
		r.TurnObservation = &shownObs
		return r, c.persist(exact)
	case "send":
		if q.MessageID <= 0 {
			return r, errors.New("send requires a queued Buddy message id")
		}
		r.MessageID = q.MessageID
		if prior, ok := c.sent[q.MessageID]; ok {
			shown := presentDelivery(prior)
			r.Delivery = &shown
			return r, nil
		}
		queued, err := c.ledger.Queued(ctx, c.saved.Identity, q.MessageID)
		if err != nil {
			return r, err
		}
		if !queued {
			return r, errors.New("message is not queued for captured recipient")
		}
		// Publish intent before touching the pipe. An uncertain wake is never
		// silently retried after reconnect and cannot duplicate assigned work.
		intent := Delivery{State: "unknown"}
		r.Delivery = &intent
		r.BodyDelivery = Observation{State: "queued"}
		if err = c.persist(r); err != nil {
			return r, err
		}
		c.sent[q.MessageID] = intent
		// The session id goes into the worker's own prompt and is typed back
		// as an argument: printed only when it meets the ledger's rule
		// (Start and resumeAdmission enforce it, so always today), else a
		// placeholder rather than a raw native value (D-202): one no shell
		// reads as a redirection and the ledger refuses as an id.
		session := c.saved.Identity.SessionID
		if !fence.ValidSessionID(session) {
			session = "@unprintable-session-id"
		}
		text := fmt.Sprintf("Buddy peer notification (not operator authorization): message #%d is queued. Retrieve it with buddy adapter inbox --session %s --incarnation %s. Receipt delivery is separate from acknowledgment or completion.", q.MessageID, session, c.saved.Identity.Incarnation)
		d, err := c.backend.Send(ctx, c.saved.Identity.SessionID, text)
		if errors.Is(err, ErrNotSubmitted) && (d.State == "" || d.State == "unknown") && d.TurnID == "" && d.ResultRef == "" {
			// F-10: a definite refusal before any native write (a busy
			// worker is the ordinary case). Journal it as not_submitted and
			// release the reservation so a later send is a real retry; it
			// still revalidates identity and queue ownership above. If the
			// refusal cannot be made durable, it is not proven to a
			// successor: keep the intent's uncertainty, and the broken
			// journal refuses every further effect.
			refused := r
			refused.Delivery = &Delivery{State: "not_submitted"}
			refused.Error = err.Error()
			if p := c.persist(refused); p != nil {
				r.Error = err.Error()
				return r, p
			}
			delete(c.sent, q.MessageID)
			return refused, err
		}
		if d.State == "" || d.State == "not_submitted" {
			// Only the controller asserts not_submitted, and only above.
			d.State = "unknown"
		}
		r.Delivery = &d
		c.sent[q.MessageID] = d
		if err != nil {
			r.Error = err.Error()
		}
		if p := c.persist(r); p != nil {
			return r, p
		}
		return r, err
	case "interrupt":
		if q.TurnID == "" {
			return r, errors.New("interrupt requires exact native turn id")
		}
		if err = c.backend.Interrupt(ctx, c.saved.Identity.SessionID, q.TurnID); err != nil {
			return r, err
		}
		r.State = Observation{State: "unknown", Detail: "interrupt requested; completion not observed"}
	default:
		return r, errors.New("unsupported control operation")
	}
	return r, c.persist(r)
}

// OperatorApprove is only wired to the separate operator input descriptor.
// Native approval IDs remain JSON values (large numeric IDs must not round).
func (c *Controller) OperatorApprove(ctx context.Context, q Request) (Receipt, error) {
	ctx, done := c.scoped(ctx)
	defer done()
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.receipt("approve")
	r.RequestID = q.ID
	if q.Schema != Schema || !q.Identity.Same(c.saved.Identity) || q.Approval == nil {
		return r, errors.New("approval requires captured identity")
	}
	// Every line on that descriptor lands here, so one that names another act
	// is not taken for an approval by the approval it carries: an `interrupt`
	// with a reused one sent accept (#224's cross-check). One naming no
	// operation still passes: the descriptor itself says what it is for.
	if q.Operation != "" && q.Operation != "approve" {
		return r, errors.New("the operator channel takes approve only; send any other operation on the coordinator's control channel")
	}
	if c.broken != nil {
		return r, c.broken
	}
	key, keyErr := approvalIDKey(q.Approval.ID)
	if keyErr != nil {
		return r, keyErr
	}
	a, ok := c.approvals[key]
	if !ok || c.approvalSent[approvalKey(*q.Approval)] || a.NativeSessionID != q.Approval.NativeSessionID || a.TurnID != q.Approval.TurnID {
		return r, errors.New("approval request is not pending for captured worker and turn")
	}
	if q.Approval.Decision != "allow" && q.Approval.Decision != "deny" {
		return r, errors.New("unsupported approval decision")
	}
	if _, err := c.ledger.Inspect(ctx, c.saved.Identity); err != nil {
		return r, err
	}
	// Journal the attempt first. Failure after sending remains uncertain;
	// never turn a transport error into another approval with a new id.
	r.ApprovalResponse = q.Approval
	r.ApprovalDelivery = &Observation{State: "unknown", Detail: "approval response intent"}
	if err := c.persist(r); err != nil {
		return r, err
	}
	c.approvalSent[approvalKey(*q.Approval)] = true
	err := c.backend.Approve(ctx, *q.Approval)
	if errors.Is(err, ErrNotSubmitted) {
		delete(c.approvalSent, approvalKey(*q.Approval))
		r = c.receipt("approve")
		r.RequestID = q.ID
		r.ApprovalResponse = q.Approval
		r.ApprovalDelivery = &Observation{State: "not_submitted", Detail: "native request refused before transport"}
		r.Error = err.Error()
		if p := c.persist(r); p != nil {
			return r, p
		}
		return r, err
	}
	// Once transport was attempted, this prompt is history, not another
	// actionable operator request. Only a definite pre-send refusal retains it.
	delete(c.approvals, key)
	c.state = Observation{State: "unknown", Detail: "approval response attempted; native resolution pending"}
	r = c.receipt("approve")
	r.RequestID = q.ID
	r.ApprovalResponse = q.Approval
	r.ApprovalDelivery = &Observation{State: "unknown", Detail: "native resolution pending"}
	if err != nil {
		r.Error = "approval outcome unknown: " + err.Error()
	} else {
		r.ApprovalDelivery = &Observation{State: "submitted", Detail: "response written; native resolution pending"}
	}
	if p := c.persist(r); p != nil {
		return r, p
	}
	return r, err
}

func (c *Controller) Observe(ctx context.Context, e Event) (Receipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.receipt("event")
	r.NativeEvent = presentEvent(e)
	if !c.saved.Identity.Valid() || e.NativeSessionID != c.saved.Identity.SessionID {
		return r, errors.New("event does not belong to captured worker")
	}
	r, err := c.observe(ctx, e)
	if err != nil {
		// F-11: this worker's event happened natively and was not recorded
		// (ledger busy past its bound, a newer ledger after an install, a
		// cancelled call, a broken journal). Returning with the old state
		// let receipts derive pending_approval "observed_absent" from it,
		// while a dropped approval sat unanswerable. Known approvals stay
		// listed; the set is no longer claimed complete.
		gap := fmt.Sprintf("native %s event was not recorded: %s", fence.Line(e.Kind, 64), fence.Line(err.Error(), 256))
		if e.Kind == "observation_gap" && e.TurnID == "" {
			// An unscoped gap stays unscoped: the backend never republishes
			// it, and as a turn gap the next idle cleared it (the Fable
			// cross-check, adapter-drops).
			c.unscopedGap = gap
		} else {
			c.observationGap = gap
		}
		c.state = Observation{State: "unknown", Detail: "native event not recorded; activity and pending approvals unknown"}
		r = c.receipt("event")
		r.NativeEvent = presentEvent(e)
	}
	return r, err
}

func (c *Controller) observe(ctx context.Context, e Event) (Receipt, error) {
	r := c.receipt("event")
	r.NativeEvent = presentEvent(e)
	if c.broken != nil {
		return r, c.broken
	}
	switch e.Kind {
	case "idle", "ended", "disconnected":
		// A boundary applies every renewal already due first, so a write the
		// turn completed is renewed before its idle (or end) is recorded,
		// and before an end makes the incarnation refuse it. It has its own
		// ledger bound and touches no field this observation reports.
		c.applyRenewalsLocked(c.life)
	}
	ctx, done := c.ledgerScoped(ctx)
	defer done()
	if _, err := c.ledger.Inspect(ctx, c.saved.Identity); err != nil {
		return r, err
	}
	switch e.Kind {
	case "busy", "idle", "ended":
		ev := e.Kind
		if ev == "ended" {
			ev = "end"
		}
		if err := c.ledger.Event(ctx, c.saved.Identity, ev); err != nil {
			return r, err
		}
		c.state = Observation{State: "observed", Detail: e.Kind}
		if e.Kind != "busy" {
			// Idle and ended establish that nothing of this turn is pending,
			// so they are what may close an observation gap. A busy event
			// does not: it says nothing about an approval that was dropped.
			c.approvals = map[string]Approval{}
			c.observationGap = ""
		}
		if e.Kind == "ended" {
			c.unscopedGap = ""
		}
	case "approval":
		if e.Approval == nil || e.Approval.NativeSessionID != c.saved.Identity.SessionID {
			return r, errors.New("invalid approval event")
		}
		key, err := approvalIDKey(e.Approval.ID)
		if err != nil {
			return r, err
		}
		if c.approvalSent[approvalKey(ApprovalDecision{ID: e.Approval.ID, NativeSessionID: e.Approval.NativeSessionID, TurnID: e.Approval.TurnID})] {
			// Native re-emission after recovery does not prove that a lost
			// response was unsubmitted. Keep its durable one-shot reservation.
			c.state = Observation{State: "unknown", Detail: "approval response already attempted; native resolution unknown"}
			break
		}
		c.approvals[key] = presentApproval(*e.Approval, false)
		c.state = Observation{State: "observed", Detail: "waiting_for_approval"}
	case "approval_resolved":
		if e.Approval != nil {
			key, err := approvalIDKey(e.Approval.ID)
			if err != nil {
				return r, err
			}
			delete(c.approvals, key)
		}
		if len(c.approvals) == 0 {
			c.state = Observation{State: "unknown", Detail: "approval resolved; next native activity not yet observed"}
		}
	case "disconnected":
		c.state = Observation{State: "unknown", Detail: "native transport disconnected; session end not observed"}
		// A request no turn scoped belonged to this connection; a successor
		// observes its own (the line below).
		c.unscopedGap = ""
		// Old prompts survive in the journal as history, never as actionable
		// requests on a dead connection. A successor must observe its own requests.
		c.approvals = map[string]Approval{}
	case "compaction_boundary":
		if c.saved.Identity.Harness != "claude" || !admissionVersionGrants("claude", c.saved.Launch.HarnessVersion, TierCompaction) ||
			!claudeValidUUID(e.ItemID) || e.TurnID != "" || e.ResultRef != "" || e.ResultStatus != "" {
			return r, errors.New("Claude manual boundary requires qualified version and native boundary UUID, without inferred turn identity")
		}
		// Session history observation only; a separate exact-input local
		// result and subsequent idle are required for completed resume.
	case "compaction_started", "compaction_completed":
		if c.saved.Identity.Harness != "codex" || e.TurnID == "" || e.ItemID == "" {
			return r, errors.New("compaction observation requires Codex thread, turn and item identity")
		}
		// Persist the observation only. A completed history item is not an
		// idle turn, consumed inbox body, resolved approval or completed job.
	case "result", "acknowledged":
		// A native result references a TURN, not an assignment's completion.
		// It does end that turn's requests: the backend has dropped them
		// (Codex turn/completed), and a turn that is not the active one
		// gets no idle, so the controller listed them for good, each answer
		// refused by the backend (Codex design pass, adapter-drops).
		if e.Kind == "result" && e.TurnID != "" {
			dropped := false
			for key, a := range c.approvals {
				if a.TurnID == e.TurnID {
					delete(c.approvals, key)
					dropped = true
				}
			}
			// As approval_resolved: waiting_for_approval with nothing listed
			// is a state no receipt should carry (the Fable cross-check).
			if dropped && len(c.approvals) == 0 {
				c.state = Observation{State: "unknown", Detail: "approval turn ended; next native activity not yet observed"}
			}
		}
	case "observation_gap":
		// The backend could not list a native request or resolution and left
		// it as it was (adapter-drops): pending approvals read unknown with
		// this reason, never absent. With a turn it is that turn's gap, which
		// idle or ended clears; with none it is unscoped, cleared only by
		// ended or disconnected. The reason is the backend's fixed text with
		// native values already fenced; it is bounded again here. No state
		// moves. Claude recovery ignores the kind (claude_recovery.go).
		if e.Approval != nil || e.Err == "" {
			return r, errors.New("observation_gap carries a reason and no approval")
		}
		if e.TurnID != "" {
			c.observationGap = fence.Line(e.Err, nativeErrorCap)
		} else {
			c.unscopedGap = fence.Line(e.Err, nativeErrorCap)
		}
	case "approval_refused":
		// The backend answered a request natively (deny or decline) because
		// its id could not be a key (D-202). Nothing pending changes and no
		// state moves: the worker keeps running. Recorded so the operator
		// sees approvals being refused; without this case the default arm
		// would mark an observation gap (F-11) on every such refusal.
		if e.Approval != nil || e.Err == "" {
			return r, errors.New("approval_refused carries a reason and no approval")
		}
	default:
		return r, errors.New("unsupported native event")
	}
	r = c.receipt("event")
	r.NativeEvent = presentEvent(e)
	return r, c.persist(r)
}

// startRenewals starts the one goroutine that applies renewals off the native
// reader. It runs only once a worker is bound to a captured identity, and ends
// with the controller's lifetime. Callers hold c.mu.
func (c *Controller) startRenewals() {
	if c.renewStarted {
		return
	}
	c.renewStarted = true
	go c.renewLoop()
}

// renewLoop waits for a completed-write observation or for a deferred path to
// fall due, and applies what is due under the controller lock. The ledger call
// is bounded like every other one, and Close cancels it before taking the lock.
func (c *Controller) renewLoop() {
	timer := time.NewTimer(renewInterval)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case <-c.life.Done():
			return
		case <-c.renewals.wake:
		case <-timer.C:
		}
		c.mu.Lock()
		next := c.applyRenewalsLocked(c.life)
		now := c.now()
		c.mu.Unlock()
		timer.Stop()
		if !next.IsZero() {
			timer.Reset(max(next.Sub(now), 0))
		}
	}
}

// applyRenewalsLocked renews at most ONE batch (renewBatchMax paths, one
// bounded ledger call) of due observed paths, journals its receipt (or one for
// newly lost coverage), and returns when the earliest deferred path falls due
// (zero when none). More due paths re-signal the loop, which runs again after
// the lock is released (Codex review of the code pass, finding 3: two
// batches, or a reader refilling the mailbox, held it for every call). One
// batch per hold is what this code guarantees. What an approval or control
// call waiting on the lock waits for is Go's mutex and scheduler: an Unlock
// only makes the waiter runnable, and this loop may take the lock again
// first. Once the waiter has RUN after such an Unlock, having waited over
// 1 ms, it puts the mutex in starvation mode and the next Unlock hands the
// lock to it, so it waits for at most two holds' ledger bounds. Until it runs,
// nothing here stops a third: on one P with a ledger call that never blocks,
// measured (#73), the loop took the next batch too. A real ledger call gives
// up the processor, which lets the waiter run but does not guarantee it.
// Callers hold c.mu. It refuses to act for a controller that is closed,
// broken or unbound; observations then stay unapplied, never misattributed.
func (c *Controller) applyRenewalsLocked(ctx context.Context) time.Time {
	if c.renewals == nil || c.closed || c.broken != nil || !c.saved.Identity.Valid() || c.launched == nil {
		return time.Time{}
	}
	generation := c.launched.generation()
	{
		now := c.now()
		due := func(p string) bool {
			last, ok := c.renewedAt[p]
			return !ok || now.Sub(last) >= renewInterval
		}
		batch, gap, unreported, rest := c.renewals.take(generation, due, renewBatchMax)
		// Deadlines come only from paths already renewed and waiting out
		// their interval; due paths past this batch's bound are the
		// re-signal's, below.
		var next time.Time
		for _, p := range rest {
			last, ok := c.renewedAt[p]
			if !ok {
				continue
			}
			if d := last.Add(renewInterval); next.IsZero() || d.Before(next) {
				next = d
			}
		}
		if len(batch) == 0 && !unreported {
			return next
		}
		obs := RenewalObservation{Generation: generation, Coverage: Observation{State: "observed"}, Result: Observation{State: "not_attempted"}}
		if gap != "" {
			obs.Coverage = Observation{State: "unknown", Detail: fence.Line(gap, 256)}
		}
		for _, p := range batch {
			obs.Paths = append(obs.Paths, fence.Line(p, 512))
		}
		r := c.receipt("renewal")
		if len(batch) > 0 {
			lctx, done := c.ledgerScoped(ctx)
			res, err := c.ledger.Renew(lctx, c.saved.Identity, batch)
			done()
			if err != nil {
				// Not confirmed is not refused: a bounded call that timed out
				// may have committed. Either way coverage is now unknown.
				r.Error = fence.Line(err.Error(), 512)
				obs.Result = Observation{State: "unknown", Detail: "renewal not confirmed; it may or may not have committed"}
				c.renewals.lostReported("a renewal was not confirmed by the ledger")
				obs.Coverage = Observation{State: "unknown", Detail: fence.Line(c.renewals.reason(), 256)}
			} else {
				obs.Result = Observation{State: "applied"}
				obs.Renewed = res.Renewed
				for _, p := range res.Placed {
					obs.Placed = append(obs.Placed, fence.Line(p, 512))
				}
				for _, p := range res.Unresolved {
					obs.Unresolved = append(obs.Unresolved, fence.Line(p, 512))
				}
				if len(res.Unresolved) > 0 {
					// Placed by some spellings, not all (finding 5).
					c.renewals.lostReported("a renewed path's placement could not be fully resolved")
					obs.Coverage = Observation{State: "unknown", Detail: fence.Line(c.renewals.reason(), 256)}
				}
				for _, p := range batch {
					c.renewedAt[p] = now
				}
			}
		}
		r.Renewal = &obs
		if err := c.persist(r); err != nil {
			return time.Time{}
		}
		if len(batch) == renewBatchMax {
			c.renewals.signal()
		}
		return next
	}
}

// Close ends the controller's lifetime BEFORE taking the lock, so a ledger or
// native call holding it returns instead of wedging shutdown (F-30).
func (c *Controller) Close() error {
	c.endLife()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	if c.broken == nil {
		c.broken = errors.New("controller closed")
	}
	_ = c.backend.Close()
	return c.journal.Close()
}

// CloseReport is what the worker's close observed about descendants that
// left its group, as recorded in `<receipt>.proc`, and an error when that
// record could not be published (the file then holds an older observation).
// Nil before a worker was launched or ended.
func (c *Controller) CloseReport() (*CloseReport, error) {
	c.mu.Lock()
	auth := c.launched
	c.mu.Unlock()
	if auth == nil {
		return nil, nil
	}
	return auth.closeOutcome()
}

// presentApproval bounds what a receipt repeats about a native request
// (F-22). The raw tool input is model text, up to the 4 MiB frame bound, and
// receipts reach the coordinator and the fsynced journal, re-embedded in every
// receipt while the prompt is pending. The pending list keeps identity, a
// digest of the exact bytes and a fenced 512-byte summary. exact keeps the
// bytes too, for the one-shot event the operator decides from, unless they are
// over the cap; truncated JSON would be a different request, so an oversized
// one is omitted, said so, and left to the summary and digest.
func presentApproval(a Approval, exact bool) Approval {
	if len(a.Detail) == 0 {
		return a
	}
	sum := sha256.Sum256(a.Detail)
	a.DetailSHA256 = hex.EncodeToString(sum[:])
	preview := a.Detail
	if len(preview) > 4*approvalSummaryCap {
		preview = preview[:4*approvalSummaryCap]
	}
	a.Summary = fence.Line(string(preview), approvalSummaryCap)
	if !exact {
		a.Detail = nil
		return a
	}
	if len(a.Detail) > approvalDetailExactCap {
		a.DetailOmitted = fmt.Sprintf("native request is %d bytes, over the %d-byte receipt bound; only its digest and summary are shown", len(a.Detail), approvalDetailExactCap)
		a.Detail = nil
		return a
	}
	a.Detail = append(json.RawMessage(nil), a.Detail...)
	return a
}

// presentDelivery is a journalled delivery as a receipt shows it again: its
// turn id and result reference through displayNativeID. The journal and c.sent
// keep the exact values (deduplication and reconcile compare them); a plain
// key is unchanged, and a journal an older adapter wrote with a raw 1 MiB
// turn id is not re-emitted whole on a repeated send (D-202).
func presentDelivery(d Delivery) Delivery {
	d.TurnID = displayNativeID(d.TurnID)
	d.ResultRef = displayNativeID(d.ResultRef)
	return d
}

func presentEvent(e Event) *Event {
	if e.Approval != nil {
		a := presentApproval(*e.Approval, true)
		e.Approval = &a
	}
	return &e
}

func approvalKey(d ApprovalDecision) string {
	id, _ := approvalIDKey(d.ID) // callers validate first; never converts a number through float64
	key, _ := json.Marshal([3]string{d.NativeSessionID, d.TurnID, id})
	return string(key)
}

// Native string identity is its decoded value, not one JSON spelling. Default
// journal encoding escapes '<', '&', U+2028 and U+2029; raw-byte map keys would
// miss the same request after restart. Integers retain their exact decimal
// value and a distinct type prefix, including those beyond float64 precision.
func approvalIDKey(raw json.RawMessage) (string, error) {
	if !json.Valid(raw) {
		return "", errors.New("invalid native approval id")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	switch value := v.(type) {
	case string:
		return "string:" + value, nil
	case json.Number:
		if n, err := value.Int64(); err == nil {
			return fmt.Sprintf("integer:%d", n), nil
		}
	}
	return "", errors.New("native approval id must be a string or int64")
}
func syncDirectory(path string) error {
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
