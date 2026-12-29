package insulin

import (
	"slices"

	"afterdose/internal/model"
)

// product is an insulin and the words people log it by. Its own name always counts.
type product struct {
	model.Insulin
	aliases []string

	// alone means the words count only when they are the whole note, because
	// they have an everyday meaning too.
	alone bool
}

// catalog lists every insulin the app can name, grouped by how it works. To add
// one, add a line with a code no other line uses.
var catalog = slices.Concat(
	group(model.Inhaled,
		product{Insulin: called("Afrezza", "AFR")},
	),
	group(model.RapidActing,
		product{Insulin: called("Fiasp", "FIA")},
		product{Insulin: called("Lyumjev", "LYU")},
		product{Insulin: called("Humalog", "HUM"), aliases: []string{"hlog"}},
		product{Insulin: called("NovoLog", "NOV"), aliases: []string{"nlog"}},
		product{Insulin: called("NovoRapid", "NRA")},
		product{Insulin: called("Admelog", "ADM")},
		product{Insulin: called("Apidra", "API")},
		product{Insulin: called("Merilog", "MER")},
		product{Insulin: called("Kirsty", "KIR")},
		product{Insulin: called("Garzulys", "GAR")},
		product{Insulin: called("Trurapi", "TRU")},
		product{Insulin: called("Insulin lispro", "LIS")},
		product{Insulin: called("Insulin aspart", "ASP")},
		product{Insulin: called("Insulin glulisine", "GLU")},
	),
	group(model.ShortActing,
		product{Insulin: called("Humulin R", "HuR"), aliases: []string{"humulin regular"}},
		product{Insulin: called("Novolin R", "NoR"), aliases: []string{"novolin regular"}},
		product{Insulin: called("Humulin R U-500", "H500"), aliases: []string{"humulin u500"}},
		product{Insulin: called("Humulin S", "HuS")},
		product{Insulin: called("Actrapid", "ACT")},
		product{Insulin: called("Regular insulin", "REG"), aliases: []string{"reg"}, alone: true},
	),
	group(model.IntermediateActing,
		product{Insulin: called("Humulin N", "HuN"), aliases: []string{"humulin nph"}},
		product{Insulin: called("Novolin N", "NoN"), aliases: []string{"novolin nph"}},
		product{Insulin: called("Humulin I", "HuI")},
		product{Insulin: called("Insulatard", "INS")},
		product{Insulin: called("Insulin NPH", "NPH"), aliases: []string{"isophane"}},
	),
	group(model.LongActing,
		product{Insulin: called("Lantus", "LAN"), aliases: []string{"lan"}},
		product{Insulin: called("Toujeo", "TOU")},
		product{Insulin: called("Basaglar", "BAS")},
		product{Insulin: called("Abasaglar", "ABA")},
		product{Insulin: called("Semglee", "SEM")},
		product{Insulin: called("Rezvoglar", "REZ")},
		product{Insulin: called("Langlara", "LGL")},
		product{Insulin: called("Levemir", "LEV")},
		product{Insulin: called("Tresiba", "TRE")},
		product{Insulin: called("Awiqli", "AWI")},
		product{Insulin: called("Insulin glargine", "GLA")},
		product{Insulin: called("Insulin detemir", "DET")},
		product{Insulin: called("Insulin degludec", "DEG")},
		product{Insulin: called("Insulin icodec", "ICO")},
		product{Insulin: called("Soliqua", "SOL"), aliases: []string{"suliqua"}},
		product{Insulin: called("Xultophy", "XUL")},
	),
	group(model.Premixed,
		product{Insulin: called("Humalog Mix 75/25", "H75"), aliases: []string{"humalog 75/25", "humalog mix", "humalog mix 25"}},
		product{Insulin: called("Humalog Mix 50/50", "H50"), aliases: []string{"humalog 50/50", "humalog mix", "humalog mix 50"}},
		product{Insulin: called("NovoLog Mix 70/30", "N70"), aliases: []string{"novolog 70/30", "novolog mix"}},
		product{Insulin: called("NovoMix 30", "NM3"), aliases: []string{"novomix"}},
		product{Insulin: called("Humulin 70/30", "Hu7")},
		product{Insulin: called("Novolin 70/30", "No7")},
		product{Insulin: called("Humulin M3", "HM3")},
		product{Insulin: called("Ryzodeg", "RYZ")},
	),
)

// Known lists the insulins in the catalog.
var Known = known()

func called(name, code string) model.Insulin { return model.Insulin{Name: name, Code: code} }

// group sets how a run of products works.
func group(action string, products ...product) []product {
	for i := range products {
		products[i].Action = action
	}
	return products
}

func known() []model.Insulin {
	all := make([]model.Insulin, len(catalog))
	for i, p := range catalog {
		all[i] = p.Insulin
	}
	return all
}

// Find returns the insulin with this name.
func Find(name string) (model.Insulin, bool) {
	i := slices.IndexFunc(Known, func(k model.Insulin) bool { return k.Name == name })
	if i < 0 {
		return model.Insulin{}, false
	}
	return Known[i], true
}
