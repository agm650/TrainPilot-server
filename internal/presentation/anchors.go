package presentation

import (
	"fmt"
	"math"
	"slices"

	"github.com/agm650/TrainPilot-server/internal/model"
)

type curve struct {
	p      [4]model.LayoutPoint
	cubic  bool
	length float64
}

func sub(a, b model.LayoutPoint) model.LayoutPoint {
	return model.LayoutPoint{X: a.X - b.X, Y: a.Y - b.Y}
}
func norm(p model.LayoutPoint) float64 { return math.Hypot(p.X, p.Y) }
func (c curve) point(t float64) model.LayoutPoint {
	if !c.cubic {
		return model.LayoutPoint{X: c.p[0].X + (c.p[3].X-c.p[0].X)*t, Y: c.p[0].Y + (c.p[3].Y-c.p[0].Y)*t}
	}
	p := c.p
	u := 1 - t
	return model.LayoutPoint{X: u*u*u*p[0].X + 3*u*u*t*p[1].X + 3*u*t*t*p[2].X + t*t*t*p[3].X, Y: u*u*u*p[0].Y + 3*u*u*t*p[1].Y + 3*u*t*t*p[2].Y + t*t*t*p[3].Y}
}
func (c curve) derivative(t float64) model.LayoutPoint {
	if !c.cubic {
		return sub(c.p[3], c.p[0])
	}
	a, b, d := sub(c.p[1], c.p[0]), sub(c.p[2], c.p[1]), sub(c.p[3], c.p[2])
	u := 1 - t
	return model.LayoutPoint{X: 3 * (u*u*a.X + 2*u*t*b.X + t*t*d.X), Y: 3 * (u*u*a.Y + 2*u*t*b.Y + t*t*d.Y)}
}
func (c curve) tangent(t float64) model.LayoutPoint {
	d := c.derivative(t)
	scale := math.Max(norm(sub(c.p[1], c.p[0])), math.Max(norm(sub(c.p[2], c.p[1])), norm(sub(c.p[3], c.p[2]))))
	if !c.cubic || norm(d) > 1e-12*scale {
		return d
	}
	// At a stationary point use the outgoing derivative. At the final end
	// approach from the preceding nonzero portion instead.
	p := c.p
	u := 1 - t
	d = model.LayoutPoint{X: 6 * (u*(p[2].X-2*p[1].X+p[0].X) + t*(p[3].X-2*p[2].X+p[1].X)), Y: 6 * (u*(p[2].Y-2*p[1].Y+p[0].Y) + t*(p[3].Y-2*p[2].Y+p[1].Y))}
	if t == 1 {
		d.X, d.Y = -d.X, -d.Y
	}
	if norm(d) > 1e-12*scale {
		return d
	}
	return model.LayoutPoint{X: 6 * (p[3].X - 3*p[2].X + 3*p[1].X - p[0].X), Y: 6 * (p[3].Y - 3*p[2].Y + 3*p[1].Y - p[0].Y)}
}

// Adaptive Simpson integration measures arc length, not the Bezier parameter.
// A hard work limit rejects extreme geometry rather than publishing a guess.
func (c curve) arc(end float64) (float64, error) {
	if !c.cubic {
		return norm(sub(c.p[3], c.p[0])) * end, nil
	}
	speed := func(t float64) float64 { return norm(c.derivative(t)) }
	count := 0
	var integrate func(float64, float64, float64, float64, float64, float64, float64, int) (float64, error)
	integrate = func(a, b, fa, fm, fb, whole, tol float64, depth int) (float64, error) {
		count++
		if count > 65536 {
			return 0, fmt.Errorf("curve integration work limit exceeded")
		}
		m := (a + b) / 2
		fl, fr := speed((a+m)/2), speed((m+b)/2)
		left, right := (m-a)*(fa+4*fl+fm)/6, (b-m)*(fm+4*fr+fb)/6
		delta := left + right - whole
		if math.IsNaN(delta) || math.IsInf(delta, 0) {
			return 0, fmt.Errorf("non-finite curve length")
		}
		if math.Abs(delta) <= 15*tol {
			return left + right + delta/15, nil
		}
		if depth == 0 {
			return 0, fmt.Errorf("curve length did not converge")
		}
		l, err := integrate(a, m, fa, fl, fm, left, tol/2, depth-1)
		if err != nil {
			return 0, err
		}
		r, err := integrate(m, b, fm, fr, fb, right, tol/2, depth-1)
		return l + r, err
	}
	fa, fm, fb := speed(0), speed(end/2), speed(end)
	estimate := end * (fa + 4*fm + fb) / 6
	tolerance := math.Min(1e-7, math.Abs(estimate)*1e-10)
	return integrate(0, end, fa, fm, fb, estimate, tolerance, 24)
}

// Resolve validates the final drawing and computes authoritative coordinates.
// It owns its symbol slice and never changes business placement or the input.
func Resolve(p model.LayoutPresentation, layout model.LayoutDefinition) (model.LayoutPresentation, error) {
	p = model.NormalizeLayoutPresentation(p)
	if err := model.ValidateLayoutPresentation(p, layout); err != nil {
		return p, err
	}
	p.Signals = slices.Clone(p.Signals)
	nodes := map[string]model.LayoutPoint{}
	sections := map[string]model.TrackSection{}
	paths := map[string]model.LayoutTrackPath{}
	signals := map[string]model.SignalDefinition{}
	for _, n := range p.Nodes {
		nodes[n.NodeID] = model.LayoutPoint{X: n.X, Y: n.Y}
	}
	for _, s := range layout.TrackSections {
		sections[s.ID] = s
	}
	for _, v := range p.TrackSections {
		paths[v.TrackSectionID] = v
	}
	for _, s := range layout.Signals {
		signals[s.ID] = s
	}
	cache := map[string][]curve{}
	for i, symbol := range p.Signals {
		if symbol.Anchor == nil {
			continue
		}
		invalid := func(err error) (model.LayoutPresentation, error) {
			return p, &model.LayoutPresentationValidationError{Code: "layout_signal_anchor_invalid", ResourceType: "signal", ResourceID: symbol.SignalID, Message: err.Error()}
		}
		a := *symbol.Anchor
		section := sections[a.TrackSectionID]
		curves, found := cache[a.TrackSectionID]
		if !found {
			start := nodes[section.NodeAID]
			for _, seg := range paths[a.TrackSectionID].Segments {
				c := curve{p: [4]model.LayoutPoint{start, {}, {}, *seg.To}, cubic: seg.Type == "cubic"}
				if c.cubic {
					c.p[1], c.p[2] = *seg.Control1, *seg.Control2
				}
				var err error
				c.length, err = c.arc(1)
				if err != nil {
					return invalid(err)
				}
				if c.length > 0 {
					curves = append(curves, c)
				}
				start = *seg.To
			}
			cache[a.TrackSectionID] = curves
		}
		total := 0.0
		for _, c := range curves {
			total += c.length
		}
		if total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
			return invalid(fmt.Errorf("anchored track must have finite nonzero length"))
		}
		distance := a.PositionRatio * total
		selected := curves[len(curves)-1]
		for j, c := range curves {
			selected = c
			if distance < c.length-math.Min(1e-9, c.length*1e-10) || j == len(curves)-1 {
				break
			}
			distance -= c.length
		}
		t := distance / selected.length
		if selected.cubic && distance > 0 && distance < selected.length {
			lo, hi := 0.0, 1.0
			for j := 0; j < 52; j++ {
				mid := (lo + hi) / 2
				length, err := selected.arc(mid)
				if err != nil {
					return invalid(err)
				}
				if length < distance {
					lo = mid
				} else {
					hi = mid
				}
			}
			t = (lo + hi) / 2
		}
		t = math.Max(0, math.Min(1, t))
		point, tangent := selected.point(t), selected.tangent(t)
		length := norm(tangent)
		if length == 0 || math.IsNaN(length) || math.IsInf(length, 0) {
			return invalid(fmt.Errorf("anchor tangent cannot be resolved"))
		}
		symbol.X = point.X - a.LateralOffset*tangent.Y/length
		symbol.Y = point.Y + a.LateralOffset*tangent.X/length
		angle := math.Atan2(tangent.Y, tangent.X)*180/math.Pi + a.RotationOffsetDegrees
		if signals[symbol.SignalID].Placement.EntryNodeID == section.NodeBID {
			angle += 180
		}
		symbol.RotationDegrees = math.Mod(math.Mod(angle, 360)+360, 360)
		symbol.Anchor = &a
		if math.IsNaN(symbol.X) || math.IsNaN(symbol.Y) || math.IsInf(symbol.X, 0) || math.IsInf(symbol.Y, 0) {
			return invalid(fmt.Errorf("anchor coordinates are not finite"))
		}
		p.Signals[i] = symbol
	}
	return p, nil
}
