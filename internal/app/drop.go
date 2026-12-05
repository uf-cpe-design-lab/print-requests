package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// Taking a part off a print: staff decide during a print that a part should
// not come out of it, either not at all or on another plate later, and may
// have the printer skip its object for the rest of the print.

// Outcomes of taking a part off a print.
const (
	TakenDropped = "dropped" // not printed at all
	TakenAgain   = "again"   // back to waiting, printed on another plate
)

// CancelObjectVerb is the device command that skips one object of a print.
const CancelObjectVerb = "core.command.cancel_object"

// takenOff is whether staff took the part off the print it was on.
func takenOff(ref *store.BedPart) bool {
	return ref.Result == TakenDropped || ref.Result == TakenAgain
}

// objectID answers the printer's number of a bed part's object.
func objectID(bed *store.Bed, ref *store.BedPart) (int, bool) {
	if bed.Gcode == nil || ref.Object == "" {
		return 0, false
	}

	for _, object := range bed.Gcode.Objects {
		if object.Name == ref.Object {
			return object.ID, true
		}
	}

	return 0, false
}

// DropPrintingPart takes a part off a bed that is printing. outcome is
// TakenDropped or TakenAgain. With cancelOnPrinter the printer is asked first
// to skip the part's object, as principal; when it refuses, nothing changes.
func (s *Service) DropPrintingPart(ctx context.Context, bedID, requestID, partID, outcome string, cancelOnPrinter bool, principal string) (*store.Bed, error) {
	if outcome != TakenDropped && outcome != TakenAgain {
		return nil, invalid("say whether the part is not printed at all or printed again later")
	}

	var (
		device string
		id     int
	)

	err := func() (err error) {
		s.Store.View(func(st *store.State) {
			var bed *store.Bed
			if bed, err = st.Bed(bedID); err != nil {
				return
			}

			if bed.Status != store.BedSending && bed.Status != store.BedPrinting {
				err = conflict("bed %s is %s; a part comes off a print only while it prints", bed.Name, bed.Status)

				return
			}

			i := slices.IndexFunc(bed.Parts, func(ref store.BedPart) bool { return ref.RequestID == requestID && ref.PartID == partID })
			if i < 0 {
				err = fmt.Errorf("%w: that part is not on bed %s", ErrNotFound, bed.Name)

				return
			}

			if takenOff(&bed.Parts[i]) {
				err = conflict("that part was taken off already")

				return
			}

			device = bed.Device

			if cancelOnPrinter {
				var ok bool
				if id, ok = objectID(bed, &bed.Parts[i]); !ok {
					err = conflict("the printer's number for this part is not known: its object is not matched in the G-code")
				}
			}
		})

		return err
	}()
	if err != nil {
		return nil, err
	}

	if cancelOnPrinter {
		if s.Fleet == nil || device == "" {
			return nil, conflict("no printer is known for this bed")
		}

		result, err := s.Fleet.Command(ctx, deviceapi.CommandParams{
			Principal: principal, ID: device, Verb: CancelObjectVerb, Args: map[string]string{"id": strconv.Itoa(id)},
		})
		if err != nil {
			return nil, conflict("the printer did not skip the part: %v", err)
		}

		if !result.OK {
			reason := result.MachineReason
			if reason == "" {
				reason = "it refused"
			}

			return nil, conflict("the printer did not skip the part: %s", reason)
		}
	}

	var out *store.Bed

	err = s.Store.Update(func(st *store.State) error {
		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		i := slices.IndexFunc(bed.Parts, func(ref store.BedPart) bool { return ref.RequestID == requestID && ref.PartID == partID })
		if i < 0 {
			return fmt.Errorf("%w: that part is not on bed %s", ErrNotFound, bed.Name)
		}

		ref := &bed.Parts[i]
		ref.Result, ref.Cancelled = outcome, cancelOnPrinter
		bed.UpdatedAt = s.now()

		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		part, err := request.Part(partID)
		if err != nil {
			return err
		}

		text := fmt.Sprintf("%s was taken off the print on %s.", partName(part), bed.Name)
		if outcome == TakenAgain {
			part.Status, part.BedID = store.PartWaiting, ""
			text = fmt.Sprintf("%s was taken off the print on %s and will be printed again on another plate.", partName(part), bed.Name)
		} else {
			part.Status, part.BedID = store.PartDropped, ""
		}

		request.Log(s.now(), principalOr(principal), store.EntryComment, text)
		request.UpdatedAt = s.now()
		out = bed

		return nil
	})

	return out, err
}

func principalOr(principal string) string {
	if principal == "" {
		return "staff"
	}

	return principal
}
