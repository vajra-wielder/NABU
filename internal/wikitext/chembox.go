package wikitext

import "strings"

// Chemistry boxes ({{Chembox}}, {{Drugbox}}): their fields by name, with
// the units the names imply, and the formula from the counts of atoms
// (C = 6, H = 12, O = 6) when none is written.

var chemKeys = map[string]string{
	"meltingptc": "Melting point", "meltingptk": "Melting point", "meltingptf": "Melting point", "meltingpt": "Melting point",
	"meltingpt_notes": "Melting point", "boilingptc": "Boiling point", "boilingptk": "Boiling point", "boilingptf": "Boiling point",
	"boilingpt": "Boiling point", "boilingpt_notes": "Boiling point", "density": "Density", "solubility": "Solubility in water",
	"solubleother": "Soluble in", "solubility_notes": "Solubility in water", "pka": "Acidity (pKa)", "pkb": "Basicity (pKb)",
	"conjugateacid": "Conjugate acid", "conjugatebase": "Conjugate base", "refractindex": "Refractive index (nD)",
	"vaporpressure": "Vapour pressure", "magsus": "Magnetic susceptibility", "molarmass": "Molar mass", "appearance": "Appearance",
	"odor": "Odour", "odour": "Odour", "criticaltp": "Critical point", "molshape": "Molecular shape", "dipole": "Dipole moment",
	"pointgroup": "Point group", "crystalstruct": "Crystal structure", "coordination": "Coordination geometry",
	"deltahf": "Std enthalpy of formation", "entropy": "Std molar entropy", "heatcapacity": "Heat capacity",
	"deltahc": "Std enthalpy of combustion", "deltagf": "Gibbs free energy of formation",
	"ghssignalword": "Signal word", "ghspictograms": "Hazard pictograms", "hphrases": "Hazard statements",
	"pphrases": "Precautionary statements", "externalsds": "Safety data sheet", "mainhazards": "Main hazards",
	"nfpa-h": "NFPA 704: health", "nfpa-f": "NFPA 704: fire", "nfpa-r": "NFPA 704: instability", "nfpa-s": "NFPA 704: special",
	"autoignitionptc": "Autoignition temperature", "autoignitionpt": "Autoignition temperature", "flashptc": "Flash point",
	"flashpt": "Flash point", "explolimits": "Explosive limits", "pel": "Permissible exposure (PEL)",
	"rel": "Recommended exposure (REL)", "idlh": "Immediate danger (IDLH)", "ld50": "Lethal dose (LD50)",
	"lc50": "Lethal concentration (LC50)", "lclo": "Lowest lethal concentration (LCLo)", "ldlo": "Lowest lethal dose (LDLo)",
	"othercompounds": "Related compounds", "otheranions": "Other anions", "othercations": "Other cations",
	"viscosity": "Viscosity", "thermalconductivity": "Thermal conductivity", "bandgap": "Band gap", "mtd": "Maximum tolerated dose",
	"halflife": "Half-life", "elimination_half-life": "Elimination half-life", "metabolism": "Metabolism",
	"protein_bound": "Protein binding", "bioavailability": "Bioavailability", "excretion": "Excretion",
	"legal_status": "Legal status", "pregnancy_category": "Pregnancy category", "dependency_liability": "Dependence liability",
	"addiction_liability": "Addiction liability", "iupac_name": "IUPAC name", "melting_point": "Melting point",
	"boiling_point": "Boiling point", "melting_high": "Melting point (highest)", "specific_rotation": "Specific rotation",
}

// drugUnits: a drug box writes only numbers for these.
var drugUnits = map[string]string{"melting_point": "°C", "boiling_point": "°C", "melting_high": "°C", "density": "g/cm<sup>3</sup>"}

func isNumber(v string) bool {
	if v == "" {
		return false
	}
	for _, r := range v {
		if !(r >= '0' && r <= '9' || r == '.' || r == '-' || r == '−' || r == '–' || r == ',') {
			return false
		}
	}
	return true
}

func init() {
	// {{ATC|B01|AC06}}: a drug's code
	reg(func(r *renderer, c *call) string { return c.arg(0) + c.arg(1) }, "atc")
	reg(func(r *renderer, c *call) string { return "Q" + c.arg(0) + c.arg(1) }, "atcvet")
}

var chemUnits = map[string]string{
	"meltingptc": "°C", "meltingptk": "K", "meltingptf": "°F", "boilingptc": "°C", "boilingptk": "K", "boilingptf": "°F",
	"autoignitionptc": "°C", "flashptc": "°C",
}

var elementSymbols = func() map[string]string {
	m := map[string]string{}
	for _, s := range strings.Fields(`H He Li Be B C N O F Ne Na Mg Al Si P S Cl Ar K Ca Sc Ti V Cr Mn Fe Co Ni Cu Zn Ga Ge As Se Br Kr
		Rb Sr Y Zr Nb Mo Tc Ru Rh Pd Ag Cd In Sn Sb Te I Xe Cs Ba La Ce Pr Nd Pm Sm Eu Gd Tb Dy Ho Er Tm Yb Lu Hf Ta W Re Os Ir Pt
		Au Hg Tl Pb Bi Po At Rn Fr Ra Ac Th Pa U Np Pu Am Cm Bk Cf Es Fm Md No Lr`) {
		m[strings.ToLower(s)] = s
	}
	return m
}()

// isChemBox reports a chemistry or drug box, or one of its sections.
func isChemBox(name string) bool {
	return strings.HasPrefix(name, "chembox") || strings.HasPrefix(name, "drugbox") || strings.HasPrefix(name, "infobox drug")
}

// chemFormula builds the formula from the counts of atoms, in the order
// given, and reports the keys it used.
func chemFormula(c *call) (string, map[string]bool) {
	used := map[string]bool{}
	var b strings.Builder
	for _, k := range c.keys {
		sym, ok := elementSymbols[k]
		if !ok {
			continue
		}
		n := strings.TrimSpace(c.named[k])
		if n == "" || n == "0" {
			used[k] = true
			continue
		}
		if !isDigits(n) {
			continue
		}
		used[k] = true
		b.WriteString(sym)
		if n != "1" {
			b.WriteString("<sub>" + n + "</sub>")
		}
	}
	return b.String(), used
}

// chemField prepares field k of a chemistry or drug box, its value v and
// its label: the names and units its key implies, its notes joined to it.
// done reports a field shown already (a database code, added to ids and
// folded away below the box; a related compound, added to b) or one shown
// with another field.
func (r *renderer) chemField(c *call, k, label, v string, b, ids *strings.Builder, rows, nIDs *int) (string, string, bool) {
	// database codes: folded away below
	if chemIDs[k] {
		if v != "" && r.infoRow(ids, escText(humanKey(k)), v) {
			*nIDs++
		}
		return "", "", true
	}
	// a note to a field goes with it: legal_au_comment
	if strings.HasSuffix(k, "_comment") || strings.HasSuffix(k, "_notes") || k == "atc_suffix" || k == "atc_supplemental" {
		if _, ok := c.named[strings.TrimSuffix(strings.TrimSuffix(k, "_comment"), "_notes")]; ok || strings.HasPrefix(k, "atc_") {
			return "", "", true
		}
	}
	if l, ok := drugLabel(k); ok {
		label = l
	}
	if k == "atc_prefix" {
		// A01 + AD05: one code
		label = "ATC code"
		v = strings.TrimSpace(v + strings.TrimSpace(c.named["atc_suffix"]))
		if sup := strings.Trim(strings.TrimSpace(c.named["atc_supplemental"]), ", "); sup != "" {
			v += ", " + sup
		}
	}
	if u := drugUnits[k]; u != "" && isNumber(v) {
		v += "&nbsp;" + u
	}
	if k == "solubility" {
		// solubility = 3, sol_units = g/L
		if u := strings.TrimSpace(c.named["sol_units"]); u != "" {
			v += "&nbsp;" + u
		}
	}
	if k == "sol_units" || k == "melting_notes" || k == "boiling_notes" || k == "density_notes" {
		return "", "", true // with their fields
	}
	for _, suf := range []string{"_comment", "_notes"} {
		if note := strings.TrimSpace(c.named[k+suf]); note != "" && v != "" {
			v += " " + note
		}
	}
	if note, ok := map[string]string{"melting_point": "melting_notes", "boiling_point": "boiling_notes", "density": "density_notes"}[k]; ok {
		if n := strings.TrimSpace(c.named[note]); n != "" && v != "" {
			v += " " + n
		}
	}
	if l, ok := chemKeys[k]; ok {
		label = l
		if u := chemUnits[k]; u != "" && v != "" && !strings.ContainsAny(v, "°K") {
			v += "&nbsp;" + u
		}
	}
	// {{Chembox Related}}: OtherFunction_label = nitrogen hydrides
	if k == "otherfunction_label" {
		if fv := strings.TrimSpace(c.named["otherfunction"]); fv != "" && v != "" {
			if r.infoRow(b, escText("Related "+v), fv) {
				*rows++
			}
		}
		return "", "", true
	}
	if strings.HasPrefix(k, "otherfunction") || k == "verifiedrevid" {
		return "", "", true
	}
	return label, v, false
}

// chemIDs are the codes of databases a chemistry or drug box lists:
// folded away under "Identifiers".
var chemIDs = map[string]bool{
	"cas_number": true, "cas_supplemental": true, "casno": true, "pubchem": true, "pubchemsubstance": true, "iuphar_ligand": true,
	"drugbank": true, "chemspiderid": true, "unii": true, "kegg": true, "kegg2": true, "chebi": true, "chembl": true,
	"nih": true, "niaid_chemdb": true, "pdb_ligand": true, "smiles": true, "stdinchi": true, "stdinchikey": true, "inchi": true,
	"inchikey": true, "dtxsid": true, "echa": true, "medlineplus": true, "dailymedid": true, "drugs.com": true,
	"licence_eu": true, "licence_us": true, "license_eu": true, "license_us": true, "synonyms": true, "jsmol": true,
	"3dmet": true, "beilstein": true, "gmelin": true, "ecnumber": true, "rtecs": true, "unnumber": true, "meshname": true,
	"comptox": true, "pubchem_cid": true, "abbreviations": true, "chemspider": true, "einecs": true, "casnumber": true,
}

var legalPlaces = map[string]string{
	"au": "Australia", "br": "Brazil", "ca": "Canada", "de": "Germany", "nz": "New Zealand", "uk": "United Kingdom",
	"us": "United States", "un": "United Nations", "eu": "European Union", "in": "India", "fr": "France", "jp": "Japan",
}

// drugLabel names a drug box's field by its key: legal_au → Legal status
// (Australia), pregnancy_us → Pregnancy category (United States).
func drugLabel(k string) (string, bool) {
	for _, p := range []struct{ prefix, label string }{{"legal_", "Legal status"}, {"pregnancy_", "Pregnancy category"}} {
		if strings.HasPrefix(k, p.prefix) {
			if place, ok := legalPlaces[strings.TrimPrefix(k, p.prefix)]; ok {
				return p.label + " (" + place + ")", true
			}
		}
	}
	switch k {
	case "inn":
		return "International name", true
	case "pronounce":
		return "Pronunciation", true
	case "tradename", "trade_name":
		return "Trade names", true
	}
	return "", false
}
