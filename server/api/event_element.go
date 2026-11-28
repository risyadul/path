package main

import "encoding/json"

// Element columns follow the M1 ClickHouse migration that replaces the 0001
// element_* columns (PLAN §10 "Element columns"). Everything that knows
// those column names lives in this file so a schema change touches one place.

const elementColumns = `element_selector, element_path_id, element_interaction,
	element_target_class, element_target_res_id, element_target_text,
	element_x_dp, element_y_dp`

const elementDetailColumns = elementColumns + `,
	element_nodes, element_bounds_x, element_bounds_y, element_bounds_w, element_bounds_h`

type element struct {
	Selector    string          `json:"selector"`
	PathID      string          `json:"path_id"`
	Interaction string          `json:"interaction"`
	Target      elementTarget   `json:"target"`
	XDp         *float64        `json:"x_dp"`
	YDp         *float64        `json:"y_dp"`
	Bounds      *elementBounds  `json:"bounds,omitempty"`
	Nodes       json.RawMessage `json:"nodes,omitempty"`
}

type elementTarget struct {
	Class *string `json:"class"`
	ResID *string `json:"res_id"`
	Text  *string `json:"text"`
}

type elementBounds struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
	W *float64 `json:"w"`
	H *float64 `json:"h"`
}

type elementRow struct {
	ElementSelector    string   `json:"element_selector"`
	ElementPathID      string   `json:"element_path_id"`
	ElementInteraction string   `json:"element_interaction"`
	ElementTargetClass *string  `json:"element_target_class"`
	ElementTargetResID *string  `json:"element_target_res_id"`
	ElementTargetText  *string  `json:"element_target_text"`
	ElementXDp         *float64 `json:"element_x_dp"`
	ElementYDp         *float64 `json:"element_y_dp"`
	ElementNodes       *string  `json:"element_nodes"`
	ElementBoundsX     *float64 `json:"element_bounds_x"`
	ElementBoundsY     *float64 `json:"element_bounds_y"`
	ElementBoundsW     *float64 `json:"element_bounds_w"`
	ElementBoundsH     *float64 `json:"element_bounds_h"`
}

// toElement returns nil for events without autocapture data.
func (row elementRow) toElement(full bool) *element {
	if row.ElementSelector == "" && row.ElementPathID == "" && row.ElementInteraction == "" {
		return nil
	}
	e := &element{
		Selector:    row.ElementSelector,
		PathID:      row.ElementPathID,
		Interaction: row.ElementInteraction,
		Target: elementTarget{
			Class: nonEmptyPtr(row.ElementTargetClass),
			ResID: nonEmptyPtr(row.ElementTargetResID),
			Text:  row.ElementTargetText,
		},
		XDp: row.ElementXDp,
		YDp: row.ElementYDp,
	}
	if !full {
		return e
	}
	e.Bounds = &elementBounds{X: row.ElementBoundsX, Y: row.ElementBoundsY, W: row.ElementBoundsW, H: row.ElementBoundsH}
	if row.ElementNodes != nil && json.Valid([]byte(*row.ElementNodes)) {
		e.Nodes = json.RawMessage(*row.ElementNodes)
	}
	return e
}
