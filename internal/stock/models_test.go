package stock

import (
	"slices"
	"testing"
	"time"
)

func TestExpiryState(t *testing.T) {
	today := time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC)
	date := func(y int, m time.Month, d int) *time.Time {
		t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		return &t
	}
	tests := []struct {
		name string
		it   Item
		want string
	}{
		{"no date", Item{Quantity: 1}, ""},
		{"expired", Item{Quantity: 1, ExpiresOn: date(2026, 10, 29)}, "expired"},
		{"expires today", Item{Quantity: 1, ExpiresOn: date(2026, 10, 30)}, "soon"},
		{"within the window", Item{Quantity: 1, ExpiresOn: date(2026, 12, 1)}, "soon"},
		{"later", Item{Quantity: 1, ExpiresOn: date(2027, 6, 30)}, ""},
		{"expired but used up", Item{Quantity: 0, ExpiresOn: date(2020, 1, 1)}, ""},
		{"expired but archived", Item{Quantity: 1, ExpiresOn: date(2020, 1, 1), ArchivedAt: date(2026, 1, 1)}, ""},
	}
	for _, tt := range tests {
		if got := tt.it.ExpiryState(today, 60); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestLevelFor(t *testing.T) {
	tests := []struct {
		name string
		it   Item
		need float64
		want StockLevel
	}{
		{"nothing left", Item{Quantity: 0}, 0, LevelOut},
		{"nothing left, asked for", Item{Quantity: 0, MinQuantity: ptr(2.0)}, 1, LevelOut},
		{"below nothing", Item{Quantity: -1}, 0, LevelOut},
		{"no minimum", Item{Quantity: 6}, 0, LevelOK},
		{"at the minimum", Item{Quantity: 2, MinQuantity: ptr(2.0)}, 0, LevelOK},
		{"below the minimum", Item{Quantity: 1, MinQuantity: ptr(2.0)}, 0, LevelLow},
		{"asks for all of it", Item{Quantity: 525}, 525, LevelOK},
		{"asks for more", Item{Quantity: 525}, 1700, LevelShort},
		{"short beats low", Item{Quantity: 525, MinQuantity: ptr(1000.0)}, 1700, LevelShort},
		{"low when enough", Item{Quantity: 525, MinQuantity: ptr(1000.0)}, 500, LevelLow},
		{"float noise is not short", Item{Quantity: 0.3}, 0.1 + 0.2, LevelOK},
		{"a hundredth more is short", Item{Quantity: 0.3}, 0.31, LevelShort},
	}
	for _, tt := range tests {
		if got := tt.it.LevelFor(tt.need); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestItemUsage(t *testing.T) {
	tests := []struct {
		u     ItemUsage
		inUse bool
		want  string
	}{
		{ItemUsage{}, false, ""},
		{ItemUsage{Purchases: 1}, true, "1 purchase"},
		{ItemUsage{Services: 2, Kits: 1}, true, "2 services and 1 kit"},
		{ItemUsage{Purchases: 5, Services: 3, Kits: 2}, true, "3 services, 2 kits and 5 purchases"},
	}
	for _, tt := range tests {
		if got := tt.u.String(); got != tt.want || tt.u.InUse() != tt.inUse {
			t.Errorf("%+v: %q in use %v, want %q %v", tt.u, got, tt.u.InUse(), tt.want, tt.inUse)
		}
	}
}

func TestSortSKUs(t *testing.T) {
	p1L := 1000.0
	p4L := 4000.0

	// Silkolene, Motorex, and KTM SKUs for engine oil
	silko1LPart := SKU{Code: "SILK-1L", Kind: SKUManufacturer, Brand: "Silkolene", PackSize: &p1L}
	silko1LBar := SKU{Code: "2031131762350", Kind: SKUBarcode, Brand: "Silkolene", PackSize: &p1L}
	silko4LPart := SKU{Code: "SILK-4L", Kind: SKUManufacturer, Brand: "Silkolene", PackSize: &p4L}
	silko4LBar := SKU{Code: "2031131763371", Kind: SKUBarcode, Brand: "Silkolene", PackSize: &p4L}

	ktm1LOEM := SKU{Code: "W6920032", Kind: SKUOEM, Brand: "KTM", PackSize: &p1L}
	ktm1LBar := SKU{Code: "2010544114383", Kind: SKUBarcode, Brand: "KTM", PackSize: &p1L}

	moto1LPart := SKU{Code: "408274", Kind: SKUManufacturer, Brand: "Motorex", PackSize: &p1L}
	moto1LBar := SKU{Code: "2011197012811", Kind: SKUBarcode, Brand: "Motorex", PackSize: &p1L}
	moto4LPart := SKU{Code: "406183", Kind: SKUManufacturer, Brand: "Motorex", PackSize: &p4L}
	moto4LBar := SKU{Code: "2011197012828", Kind: SKUBarcode, Brand: "Motorex", PackSize: &p4L}

	skus := []SKU{
		moto4LBar, moto1LPart, silko4LBar, ktm1LBar,
		moto1LBar, silko1LPart, moto4LPart, silko4LPart,
		ktm1LOEM, silko1LBar,
	}

	t.Run("Silkolene brand stocked", func(t *testing.T) {
		got := SortSKUs(skus, "Silkolene")
		wantCodes := []string{
			"SILK-1L", "2031131762350", "SILK-4L", "2031131763371",
			"W6920032", "2010544114383",
			"408274", "2011197012811", "406183", "2011197012828",
		}
		if len(got) != len(wantCodes) {
			t.Fatalf("got %d SKUs, want %d", len(got), len(wantCodes))
		}
		for i, w := range wantCodes {
			if got[i].Code != w {
				t.Errorf("[%d] got code %s, want %s", i, got[i].Code, w)
			}
		}
	})

	t.Run("KTM brand stocked", func(t *testing.T) {
		got := SortSKUs(skus, "KTM")
		wantCodes := []string{
			"W6920032", "2010544114383",
			"408274", "2011197012811", "406183", "2011197012828",
			"SILK-1L", "2031131762350", "SILK-4L", "2031131763371",
		}
		for i, w := range wantCodes {
			if got[i].Code != w {
				t.Errorf("[%d] got code %s, want %s", i, got[i].Code, w)
			}
		}
	})

	t.Run("Bajaj brand stocked for filter", func(t *testing.T) {
		p1pc := 1.0
		filterSKUs := []SKU{
			{Code: "50138015000", Kind: SKUOEM, Brand: "KTM", PackSize: &p1pc},
			{Code: "2010544114383", Kind: SKUBarcode, Brand: "KTM", PackSize: &p1pc},
			{Code: "XF155", Kind: SKUManufacturer, Brand: "HifloFiltro", PackSize: &p1pc},
			{Code: "224225110287", Kind: SKUBarcode, Brand: "Hiflofiltro", PackSize: &p1pc},
			{Code: "QG571014", Kind: SKUManufacturer, Brand: "Bajaj", PackSize: &p1pc},
		}
		got := SortSKUs(filterSKUs, "Bajaj")
		wantCodes := []string{"QG571014", "50138015000", "2010544114383", "XF155", "224225110287"}
		for i, w := range wantCodes {
			if got[i].Code != w {
				t.Errorf("[%d] got code %s, want %s", i, got[i].Code, w)
			}
		}
	})

	t.Run("Full tier order: item brand, OEM, Manufacturer, Retailer, Other", func(t *testing.T) {
		p1pc := 1.0
		skus := []SKU{
			{Code: "OTHER-1", Kind: SKUOther, Brand: "Misc", PackSize: &p1pc},
			{Code: "RET-BAR", Kind: SKUBarcode, Brand: "Louis", PackSize: &p1pc},
			{Code: "RET-1", Kind: SKURetailer, Brand: "Louis", PackSize: &p1pc},
			{Code: "MFG-BAR", Kind: SKUBarcode, Brand: "HifloFiltro", PackSize: &p1pc},
			{Code: "MFG-1", Kind: SKUManufacturer, Brand: "HifloFiltro", PackSize: &p1pc},
			{Code: "OEM-BAR", Kind: SKUBarcode, Brand: "Yamaha", PackSize: &p1pc},
			{Code: "OEM-1", Kind: SKUOEM, Brand: "Yamaha", PackSize: &p1pc},
			{Code: "ITEM-BAR", Kind: SKUBarcode, Brand: "Brembo", PackSize: &p1pc},
			{Code: "ITEM-1", Kind: SKUManufacturer, Brand: "Brembo", PackSize: &p1pc},
		}
		got := SortSKUs(skus, "Brembo")
		wantCodes := []string{
			"ITEM-1", "ITEM-BAR",
			"OEM-1", "OEM-BAR",
			"MFG-1", "MFG-BAR",
			"RET-BAR", "RET-1", // the kinds' order within a brand
			"OTHER-1",
		}
		for i, w := range wantCodes {
			if got[i].Code != w {
				t.Errorf("[%d] got code %s, want %s", i, got[i].Code, w)
			}
		}
	})

	t.Run("Reading order", func(t *testing.T) {
		for _, tc := range []struct {
			name, brand string
			skus        []SKU
			want        []string
		}{
			{"Silkolene", "Silkolene", silkoleneOil(), []string{
				"701449901", "2031131762350", "X1F648", "702013705", "2031131763371", "G00NMF",
				"408274", "2011197012811", "406183", "2011197012828",
			}},
			{"Motorex", "Motorex", motorexOil(), []string{
				"408249", "2011197124415", "MX 014614", "405664", "2011197124392", "MX 014621",
				"W6920032", "W6913033",
			}},
			{"a brand's codes stay together", "Motorex", []SKU{
				{Code: "MX", Kind: SKUManufacturer, Brand: "Motorex"},
				{Code: "KTM-OEM", Kind: SKUOEM, Brand: "KTM"},
				{Code: "KTM-RET", Kind: SKURetailer, Brand: "KTM"},
				{Code: "HF", Kind: SKUManufacturer, Brand: "Hiflofiltro"},
			}, []string{"MX", "KTM-OEM", "KTM-RET", "HF"}},
			{"the exact brand before one that starts with it", "Motorex", []SKU{
				{Code: "MXR-1", Kind: SKUManufacturer, Brand: "Motorex Racing", PackSize: pack(1000)},
				{Code: "MX-BAR", Kind: SKUBarcode, Brand: "Motorex", PackSize: pack(1000)},
				{Code: "MX-1", Kind: SKUManufacturer, Brand: "Motorex", PackSize: pack(1000)},
			}, []string{"MX-1", "MX-BAR", "MXR-1"}},
			{"an OEM item's brands by name", "OEM", []SKU{
				{Code: "HF", Kind: SKUManufacturer, Brand: "Hiflofiltro"},
				{Code: "X-OEM", Kind: SKUOEM, Brand: "Yamaha"},
				{Code: "KTM-BAR", Kind: SKUBarcode, Brand: "KTM"},
				{Code: "KTM", Kind: SKUOEM, Brand: "KTM"},
			}, []string{"KTM", "KTM-BAR", "X-OEM", "HF"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if got := skuCodes(SortSKUs(tc.skus, tc.brand)); !slices.Equal(got, tc.want) {
					t.Errorf("got  %v\nwant %v", got, tc.want)
				}
			})
		}
	})

	t.Run("Empty and single SKU", func(t *testing.T) {
		if got := SortSKUs(nil, "KTM"); len(got) != 0 {
			t.Errorf("expected empty, got %v", got)
		}
		single := []SKU{{Code: "123"}}
		if got := SortSKUs(single, "KTM"); len(got) != 1 || got[0].Code != "123" {
			t.Errorf("expected single, got %v", got)
		}
	})
}

func TestItemDisplaySKUs(t *testing.T) {
	it := Item{
		Brand: "Bajaj",
		SKUs: []SKU{
			{Code: "KTM1", Kind: SKUOEM, Brand: "KTM"},
			{Code: "BAJAJ1", Kind: SKUManufacturer, Brand: "Bajaj"},
		},
	}
	got := it.DisplaySKUs()
	if len(got) != 2 || got[0].Code != "BAJAJ1" || got[1].Code != "KTM1" {
		t.Errorf("DisplaySKUs() = %v, want BAJAJ1 before KTM1", got)
	}
}

func TestItemFits(t *testing.T) {
	for _, c := range []struct {
		ids  []int64
		v    int64
		want bool
	}{
		{nil, 1, true}, // General fits any vehicle
		{[]int64{1}, 1, true},
		{[]int64{2, 1}, 1, true},
		{[]int64{2}, 1, false},
	} {
		if got := (Item{VehicleIDs: c.ids}).Fits(c.v); got != c.want {
			t.Errorf("Item%v.Fits(%d) = %v, want %v", c.ids, c.v, got, c.want)
		}
	}
}

// A pack reads in the unit it was typed in; with none, in the largest that
// fits; a unit of the other system is refused.
func TestSKUPack(t *testing.T) {
	p := func(f float64) *float64 { return &f }
	for _, tt := range []struct {
		sku  SKU
		u    Unit
		want string
	}{
		{SKU{PackSize: p(1000), PackUnit: "l"}, UnitML, "1 L"},
		{SKU{PackSize: p(1000), PackUnit: "ml"}, UnitML, "1\u202f000 ml"},
		{SKU{PackSize: p(1000)}, UnitML, "1 L"},
		{SKU{PackSize: p(500), PackUnit: "l"}, UnitML, "500 ml"},
		{SKU{PackSize: p(32), PackUnit: "floz"}, UnitFlOz, "32 fl oz"},
		{SKU{PackSize: p(160), PackUnit: "qt"}, UnitFlOz, "5 qt"},
		{SKU{PackSize: p(2), PackUnit: "pcs"}, UnitPiece, "2 pcs"},
		{SKU{}, UnitML, ""},
	} {
		if got := tt.sku.Pack(tt.u); got != tt.want {
			t.Errorf("%v %q of %s = %q, want %q", *orZero(tt.sku.PackSize), tt.sku.PackUnit, tt.u, got, tt.want)
		}
	}
	for _, tt := range []struct {
		sku SKU
		ok  bool
	}{
		{SKU{Code: "A", PackSize: p(1000), PackUnit: "l"}, true},
		{SKU{Code: "A", PackSize: p(32), PackUnit: "qt"}, false},
		{SKU{Code: "A", PackUnit: "l"}, false},
	} {
		in := ItemInput{Name: "Oil", Unit: UnitML, SKUs: []SKU{tt.sku}}
		in.Normalize()
		if _, bad := in.Validate()["sku_0"]; bad == tt.ok {
			t.Errorf("%+v: refused %v, want %v", tt.sku, bad, !tt.ok)
		}
	}
}

func orZero(f *float64) *float64 {
	if f == nil {
		return new(float64)
	}
	return f
}

func skuCodes(skus []SKU) []string {
	out := make([]string, len(skus))
	for i, s := range skus {
		out[i] = s.Code
	}
	return out
}

func pack(v float64) *float64 { return &v }

// silkoleneOil is the Silkolene oil's SKUs in the order they were added:
// its retailer codes last.
func silkoleneOil() []SKU {
	return []SKU{
		{Code: "701449901", Kind: SKUManufacturer, Brand: "Silkolene", PackSize: pack(1000)},
		{Code: "2031131762350", Kind: SKUBarcode, Brand: "Silkolene", PackSize: pack(1000)},
		{Code: "702013705", Kind: SKUManufacturer, Brand: "Silkolene", PackSize: pack(4000)},
		{Code: "2031131763371", Kind: SKUBarcode, Brand: "Silkolene", PackSize: pack(4000)},
		{Code: "408274", Kind: SKUManufacturer, Brand: "Motorex", PackSize: pack(1000)},
		{Code: "2011197012811", Kind: SKUBarcode, Brand: "Motorex", PackSize: pack(1000)},
		{Code: "406183", Kind: SKUManufacturer, Brand: "Motorex", PackSize: pack(4000)},
		{Code: "2011197012828", Kind: SKUBarcode, Brand: "Motorex", PackSize: pack(4000)},
		{Code: "X1F648", Kind: SKURetailer, Brand: "Silkolene", PackSize: pack(1000)},
		{Code: "G00NMF", Kind: SKURetailer, Brand: "Silkolene", PackSize: pack(4000)},
	}
}

// motorexOil is a Motorex oil with KTM's OEM numbers, added in no order.
func motorexOil() []SKU {
	return []SKU{
		{Code: "MX 014621", Kind: SKURetailer, Brand: "Motorex", PackSize: pack(4000)},
		{Code: "405664", Kind: SKUManufacturer, Brand: "Motorex", PackSize: pack(4000)},
		{Code: "W6913033", Kind: SKUOEM, Brand: "KTM", PackSize: pack(4000)},
		{Code: "MX 014614", Kind: SKURetailer, Brand: "Motorex", PackSize: pack(1000)},
		{Code: "2011197124415", Kind: SKUBarcode, Brand: "Motorex", PackSize: pack(1000)},
		{Code: "408249", Kind: SKUManufacturer, Brand: "Motorex", PackSize: pack(1000)},
		{Code: "2011197124392", Kind: SKUBarcode, Brand: "Motorex", PackSize: pack(4000)},
		{Code: "W6920032", Kind: SKUOEM, Brand: "KTM", PackSize: pack(1000)},
	}
}

func TestSortFormSKUs(t *testing.T) {
	bajajFilter := []SKU{
		{Code: "QP581003", Kind: SKUManufacturer, Brand: "Bajaj", PackSize: pack(1)},
		{Code: "224225124345", Kind: SKUBarcode, Brand: "Hiflofiltro", PackSize: pack(1)},
		{Code: "2010544097518", Kind: SKUBarcode, Brand: "KTM", PackSize: pack(1)},
		{Code: "XFA6303", Kind: SKUManufacturer, Brand: "Hiflofiltro", PackSize: pack(1)},
		{Code: "53006015000", Kind: SKUOEM, Brand: "KTM", PackSize: pack(1)},
	}
	for _, tc := range []struct {
		name, brand string
		skus        []SKU
		want        []string
	}{
		{"the OEM's brand above the item's", "Motorex", motorexOil(), []string{
			"W6920032", "W6913033",
			"408249", "2011197124415", "MX 014614", "405664", "2011197124392", "MX 014621",
		}},
		{"the OEM's brand, the item's, then the rest", "Bajaj", bajajFilter, []string{
			"53006015000", "2010544097518", "QP581003", "XFA6303", "224225124345",
		}},
		{"without an OEM, as the item page", "Silkolene", silkoleneOil(), []string{
			"701449901", "2031131762350", "X1F648", "702013705", "2031131763371", "G00NMF",
			"408274", "2011197012811", "406183", "2011197012828",
		}},
		{"every kind of the OEM's brand first", "Motorex", []SKU{
			{Code: "MOTO", Kind: SKUManufacturer, Brand: "Motorex"},
			{Code: "KTM-OTHER", Kind: SKUOther, Brand: "KTM"},
			{Code: "KTM-RET", Kind: SKURetailer, Brand: "KTM"},
			{Code: "KTM-MFG", Kind: SKUManufacturer, Brand: "KTM"},
			{Code: "KTM-OEM", Kind: SKUOEM, Brand: "KTM"},
		}, []string{"KTM-OEM", "KTM-MFG", "KTM-RET", "KTM-OTHER", "MOTO"}},
		{"a blank OEM first, then by brand and pack", "Brembo", []SKU{
			{Code: "BR-1", Kind: SKUManufacturer, Brand: "Brembo", PackSize: pack(1)},
			{Code: "LOUIS", Kind: SKURetailer, Brand: "Louis"},
			{Code: "OEM", Kind: SKUOEM},
			{Code: "BR", Kind: SKUManufacturer, Brand: "Brembo"},
		}, []string{"OEM", "BR", "BR-1", "LOUIS"}},
		{"a brand's codes stay together", "Bajaj", []SKU{
			{Code: "HF", Kind: SKUManufacturer, Brand: "Hiflofiltro", PackSize: pack(1)},
			{Code: "HR", Kind: SKURetailer, Brand: "Hiflofiltro", PackSize: pack(1)},
			{Code: "KN", Kind: SKUManufacturer, Brand: "K&N", PackSize: pack(1)},
			{Code: "BJ", Kind: SKUManufacturer, Brand: "Bajaj", PackSize: pack(1)},
		}, []string{"BJ", "HF", "HR", "KN"}},
		{"the item's OEM brand before other OEM brands", "KTM", []SKU{
			{Code: "MX", Kind: SKUManufacturer, Brand: "Motorex"},
			{Code: "HQ-OEM", Kind: SKUOEM, Brand: "Husqvarna"},
			{Code: "GG-OEM", Kind: SKUOEM, Brand: "GasGas"},
			{Code: "KTM-OEM", Kind: SKUOEM, Brand: "KTM"},
		}, []string{"KTM-OEM", "GG-OEM", "HQ-OEM", "MX"}},
		{"an OEM item", "OEM", []SKU{
			{Code: "HF", Kind: SKUManufacturer, Brand: "Hiflofiltro"},
			{Code: "X-OEM", Kind: SKUOEM, Brand: "Yamaha"},
			{Code: "KTM-BAR", Kind: SKUBarcode, Brand: "KTM"},
			{Code: "KTM", Kind: SKUOEM, Brand: "KTM"},
		}, []string{"KTM", "KTM-BAR", "X-OEM", "HF"}},
		{"empty", "KTM", nil, []string{}},
		{"single", "KTM", []SKU{{Code: "123"}}, []string{"123"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := skuCodes(SortFormSKUs(tc.skus, tc.brand)); !slices.Equal(got, tc.want) {
				t.Errorf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
}

// Trash rows: the label without why it is there, which the verb says.
func TestTrashTitleAndVerb(t *testing.T) {
	for _, tt := range []struct{ kind, label, title, verb string }{
		{"bought", "Shopping list: Pads (bought)", "Shopping list: Pads", "Bought"},
		{"shopping", "Shopping list: Rags (added to stock)", "Shopping list: Rags", "Added to stock"},
		{"shopping", "Shopping list: Rags (ticked off)", "Shopping list: Rags", "Ticked off"},
		{"shopping", "Shopping list: Rags (blue)", "Shopping list: Rags (blue)", "Removed"},
		{"photo", "Photo: Pads", "Photo: Pads", "Removed"},
		{"photo", "Photo: Pads (replaced)", "Photo: Pads", "Replaced"},
		{"item", "Item: Pads (replaced)", "Item: Pads (replaced)", "Deleted"},
		{"kit", "Kit: Chain (Kestrel)", "Kit: Chain (Kestrel)", "Deleted"},
	} {
		e := TrashEntry{Kind: tt.kind, Label: tt.label}
		if e.Title() != tt.title || e.Verb() != tt.verb {
			t.Errorf("%s: %q, %q", tt.label, e.Title(), e.Verb())
		}
	}
}
