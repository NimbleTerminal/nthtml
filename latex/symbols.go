package latex

// atomClass models TeX's eight math atom classes (The TeXbook, Ch. 17-18).
type atomClass uint8

const (
	atomOrd atomClass = iota
	atomOp
	atomBin
	atomRel
	atomOpen
	atomClose
	atomPunct
	atomInner
	atomSpace // explicit horizontal space/kern
)

type mathVariant uint8

const (
	variantDefault      mathVariant = iota
	variantNormal                   // \mathrm, \rm
	variantItalic                   // \mathit, \it
	variantBold                     // \mathbf, \bf
	variantBoldItalic               // \boldsymbol, \bm
	variantDoubleStruck             // \mathbb, \Bbb
	variantScript                   // \mathcal, \mathscr, \cal
	variantFraktur                  // \mathfrak, \frak
	variantSansSerif                // \mathsf, \sf
	variantMonospace                // \mathtt, \tt
)

type symTag uint8

const (
	symMI symTag = iota
	symMN
	symMO
)

type symbolSpec struct {
	text          string
	tag           symTag
	class         atomClass
	upright       bool // emit mathvariant="normal" on 1-char <mi> when variantDefault
	largeop       bool
	movablelimits bool
	nonStretchy   bool // force stretchy="false" on <mo> when used outside \left/\right/\big
	zeroSpace     bool // force lspace="0em" rspace="0em" on <mo> (e.g. TeX | and \|)
}

var greekUpperOrder = [...]rune{
	'Γ', 'Δ', 'Θ', 'Λ', 'Ξ', 'Π', 'Σ', 'Υ', 'Φ', 'Ψ', 'Ω',
}

// Lookup tables for upright uppercase Greek indices in Unicode Mathematical blocks
var greekUpperMathOffset = map[rune]rune{
	'Γ': 2, 'Δ': 3, 'Θ': 7, 'Λ': 10, 'Ξ': 13,
	'Π': 15, 'Σ': 17, 'Υ': 20, 'Φ': 21, 'Ψ': 23, 'Ω': 24,
}

var greekLowerMathOffset = map[rune]rune{
	'α': 0, 'β': 1, 'γ': 2, 'δ': 3, 'ε': 4, 'ζ': 5,
	'η': 6, 'θ': 7, 'ι': 8, 'κ': 9, 'λ': 10, 'μ': 11,
	'ν': 12, 'ξ': 13, 'ο': 14, 'π': 15, 'ρ': 16, 'ς': 17,
	'σ': 18, 'τ': 19, 'υ': 20, 'φ': 21, 'χ': 22, 'ψ': 23, 'ω': 24,
	'∂': 25, 'ϵ': 26, 'ϑ': 27, 'ϰ': 28, 'ϕ': 29, 'ϱ': 30, 'ϖ': 31,
}

// applyMathVariant maps rune r under TeX math font command v into its W3C
// MathML Core Unicode Mathematical Alphanumeric code point (Appendix C).
// Returns the mapped rune and whether mathvariant="normal" is required.
func applyMathVariant(r rune, v mathVariant, defaultUpright bool) (rune, bool) {
	switch v {
	case variantDefault:
		return r, defaultUpright
	case variantNormal:
		return r, true
	case variantItalic:
		if r >= 'A' && r <= 'Z' {
			return 0x1D434 + (r - 'A'), false
		}
		if r == 'h' {
			return 0x210E, false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D44E + (r - 'a'), false
		}
		if off, ok := greekUpperMathOffset[r]; ok {
			return 0x1D6E2 + off, false
		}
		if off, ok := greekLowerMathOffset[r]; ok {
			return 0x1D6FC + off, false
		}
		return r, false
	case variantBold:
		if r >= 'A' && r <= 'Z' {
			return 0x1D400 + (r - 'A'), false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D41A + (r - 'a'), false
		}
		if r >= '0' && r <= '9' {
			return 0x1D7CE + (r - '0'), false
		}
		if off, ok := greekUpperMathOffset[r]; ok {
			return 0x1D6A8 + off, false
		}
		if off, ok := greekLowerMathOffset[r]; ok {
			return 0x1D6C2 + off, false
		}
		if r == '∇' {
			return 0x1D6C1, false
		}
		return r, defaultUpright
	case variantBoldItalic:
		if r >= 'A' && r <= 'Z' {
			return 0x1D468 + (r - 'A'), false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D482 + (r - 'a'), false
		}
		if r >= '0' && r <= '9' {
			return 0x1D7CE + (r - '0'), false
		}
		if off, ok := greekUpperMathOffset[r]; ok {
			if defaultUpright {
				return 0x1D6A8 + off, false
			}
			return 0x1D71C + off, false
		}
		if off, ok := greekLowerMathOffset[r]; ok {
			return 0x1D736 + off, false
		}
		if r == '∇' {
			return 0x1D735, false
		}
		return r, defaultUpright
	case variantDoubleStruck:
		switch r {
		case 'C':
			return 0x2102, false
		case 'H':
			return 0x210D, false
		case 'N':
			return 0x2115, false
		case 'P':
			return 0x2119, false
		case 'Q':
			return 0x211A, false
		case 'R':
			return 0x211D, false
		case 'Z':
			return 0x2124, false
		}
		if r >= 'A' && r <= 'Z' {
			return 0x1D538 + (r - 'A'), false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D552 + (r - 'a'), false
		}
		if r >= '0' && r <= '9' {
			return 0x1D7D8 + (r - '0'), false
		}
		return r, defaultUpright
	case variantScript:
		switch r {
		case 'B':
			return 0x212C, false
		case 'E':
			return 0x2130, false
		case 'F':
			return 0x2131, false
		case 'H':
			return 0x210B, false
		case 'I':
			return 0x2110, false
		case 'L':
			return 0x2112, false
		case 'M':
			return 0x2133, false
		case 'R':
			return 0x211B, false
		case 'e':
			return 0x212F, false
		case 'g':
			return 0x210A, false
		case 'o':
			return 0x2134, false
		}
		if r >= 'A' && r <= 'Z' {
			return 0x1D49C + (r - 'A'), false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D4B6 + (r - 'a'), false
		}
		return r, defaultUpright
	case variantFraktur:
		switch r {
		case 'C':
			return 0x212D, false
		case 'H':
			return 0x210C, false
		case 'I':
			return 0x2111, false
		case 'R':
			return 0x211C, false
		case 'Z':
			return 0x2128, false
		}
		if r >= 'A' && r <= 'Z' {
			return 0x1D504 + (r - 'A'), false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D51E + (r - 'a'), false
		}
		return r, defaultUpright
	case variantSansSerif:
		if r >= 'A' && r <= 'Z' {
			return 0x1D5A0 + (r - 'A'), false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D5BA + (r - 'a'), false
		}
		if r >= '0' && r <= '9' {
			return 0x1D7E2 + (r - '0'), false
		}
		return r, defaultUpright
	case variantMonospace:
		if r >= 'A' && r <= 'Z' {
			return 0x1D670 + (r - 'A'), false
		}
		if r >= 'a' && r <= 'z' {
			return 0x1D68A + (r - 'a'), false
		}
		if r >= '0' && r <= '9' {
			return 0x1D7F6 + (r - '0'), false
		}
		return r, defaultUpright
	}
	return r, defaultUpright
}

var controlSymbols = map[string]symbolSpec{
	// Lowercase Greek (italic via MathML Core math-auto)
	"alpha":      {text: "α", tag: symMI, class: atomOrd},
	"beta":       {text: "β", tag: symMI, class: atomOrd},
	"gamma":      {text: "γ", tag: symMI, class: atomOrd},
	"delta":      {text: "δ", tag: symMI, class: atomOrd},
	"epsilon":    {text: "ϵ", tag: symMI, class: atomOrd},
	"varepsilon": {text: "ε", tag: symMI, class: atomOrd},
	"zeta":       {text: "ζ", tag: symMI, class: atomOrd},
	"eta":        {text: "η", tag: symMI, class: atomOrd},
	"theta":      {text: "θ", tag: symMI, class: atomOrd},
	"vartheta":   {text: "ϑ", tag: symMI, class: atomOrd},
	"iota":       {text: "ι", tag: symMI, class: atomOrd},
	"kappa":      {text: "κ", tag: symMI, class: atomOrd},
	"varkappa":   {text: "ϰ", tag: symMI, class: atomOrd},
	"lambda":     {text: "λ", tag: symMI, class: atomOrd},
	"mu":         {text: "μ", tag: symMI, class: atomOrd},
	"nu":         {text: "ν", tag: symMI, class: atomOrd},
	"xi":         {text: "ξ", tag: symMI, class: atomOrd},
	"omicron":    {text: "ο", tag: symMI, class: atomOrd},
	"pi":         {text: "π", tag: symMI, class: atomOrd},
	"varpi":      {text: "ϖ", tag: symMI, class: atomOrd},
	"rho":        {text: "ρ", tag: symMI, class: atomOrd},
	"varrho":     {text: "ϱ", tag: symMI, class: atomOrd},
	"sigma":      {text: "σ", tag: symMI, class: atomOrd},
	"varsigma":   {text: "ς", tag: symMI, class: atomOrd},
	"tau":        {text: "τ", tag: symMI, class: atomOrd},
	"upsilon":    {text: "υ", tag: symMI, class: atomOrd},
	"phi":        {text: "ϕ", tag: symMI, class: atomOrd},
	"varphi":     {text: "φ", tag: symMI, class: atomOrd},
	"chi":        {text: "χ", tag: symMI, class: atomOrd},
	"psi":        {text: "ψ", tag: symMI, class: atomOrd},
	"omega":      {text: "ω", tag: symMI, class: atomOrd},
	"digamma":    {text: "ϝ", tag: symMI, class: atomOrd},

	// Upright Uppercase Greek (TeX default)
	"Gamma":   {text: "Γ", tag: symMI, class: atomOrd, upright: true},
	"Delta":   {text: "Δ", tag: symMI, class: atomOrd, upright: true},
	"Theta":   {text: "Θ", tag: symMI, class: atomOrd, upright: true},
	"Lambda":  {text: "Λ", tag: symMI, class: atomOrd, upright: true},
	"Xi":      {text: "Ξ", tag: symMI, class: atomOrd, upright: true},
	"Pi":      {text: "Π", tag: symMI, class: atomOrd, upright: true},
	"Sigma":   {text: "Σ", tag: symMI, class: atomOrd, upright: true},
	"Upsilon": {text: "Υ", tag: symMI, class: atomOrd, upright: true},
	"Phi":     {text: "Φ", tag: symMI, class: atomOrd, upright: true},
	"Psi":     {text: "Ψ", tag: symMI, class: atomOrd, upright: true},
	"Omega":   {text: "Ω", tag: symMI, class: atomOrd, upright: true},

	// Italic Uppercase Greek (amsmath \varGamma..\varOmega)
	"varGamma":   {text: "Γ", tag: symMI, class: atomOrd},
	"varDelta":   {text: "Δ", tag: symMI, class: atomOrd},
	"varTheta":   {text: "Θ", tag: symMI, class: atomOrd},
	"varLambda":  {text: "Λ", tag: symMI, class: atomOrd},
	"varXi":      {text: "Ξ", tag: symMI, class: atomOrd},
	"varPi":      {text: "Π", tag: symMI, class: atomOrd},
	"varSigma":   {text: "Σ", tag: symMI, class: atomOrd},
	"varUpsilon": {text: "Υ", tag: symMI, class: atomOrd},
	"varPhi":     {text: "Φ", tag: symMI, class: atomOrd},
	"varPsi":     {text: "Ψ", tag: symMI, class: atomOrd},
	"varOmega":   {text: "Ω", tag: symMI, class: atomOrd},

	// Ordinary symbols
	"infty":          {text: "∞", tag: symMI, class: atomOrd, upright: true},
	"partial":        {text: "∂", tag: symMI, class: atomOrd, upright: true},
	"nabla":          {text: "∇", tag: symMI, class: atomOrd, upright: true},
	"emptyset":       {text: "∅", tag: symMI, class: atomOrd, upright: true},
	"varnothing":     {text: "⌀", tag: symMI, class: atomOrd, upright: true},
	"aleph":          {text: "ℵ", tag: symMI, class: atomOrd, upright: true},
	"beth":           {text: "ℶ", tag: symMI, class: atomOrd, upright: true},
	"gimel":          {text: "ℷ", tag: symMI, class: atomOrd, upright: true},
	"daleth":         {text: "ℸ", tag: symMI, class: atomOrd, upright: true},
	"hbar":           {text: "ℏ", tag: symMI, class: atomOrd},
	"hslash":         {text: "ℏ", tag: symMI, class: atomOrd},
	"ell":            {text: "ℓ", tag: symMI, class: atomOrd},
	"wp":             {text: "℘", tag: symMI, class: atomOrd, upright: true},
	"Re":             {text: "ℜ", tag: symMI, class: atomOrd, upright: true},
	"Im":             {text: "ℑ", tag: symMI, class: atomOrd, upright: true},
	"Finv":           {text: "Ⅎ", tag: symMI, class: atomOrd, upright: true},
	"Game":           {text: "⅁", tag: symMI, class: atomOrd, upright: true},
	"complement":     {text: "∁", tag: symMI, class: atomOrd, upright: true},
	"eth":            {text: "ð", tag: symMI, class: atomOrd},
	"imath":          {text: "𝚤", tag: symMI, class: atomOrd},
	"jmath":          {text: "𝚥", tag: symMI, class: atomOrd},
	"forall":         {text: "∀", tag: symMO, class: atomOrd},
	"exists":         {text: "∃", tag: symMO, class: atomOrd},
	"nexists":        {text: "∄", tag: symMO, class: atomOrd},
	"neg":            {text: "¬", tag: symMO, class: atomOrd},
	"lnot":           {text: "¬", tag: symMO, class: atomOrd},
	"top":            {text: "⊤", tag: symMI, class: atomOrd, upright: true},
	"bot":            {text: "⊥", tag: symMI, class: atomOrd, upright: true},
	"angle":          {text: "∠", tag: symMI, class: atomOrd, upright: true},
	"measuredangle":  {text: "∡", tag: symMI, class: atomOrd, upright: true},
	"sphericalangle": {text: "∢", tag: symMI, class: atomOrd, upright: true},
	"triangle":       {text: "△", tag: symMI, class: atomOrd, upright: true},
	"blacktriangle":  {text: "▲", tag: symMI, class: atomOrd, upright: true},
	"triangledown":   {text: "▽", tag: symMI, class: atomOrd, upright: true},
	"square":         {text: "□", tag: symMI, class: atomOrd, upright: true},
	"Box":            {text: "□", tag: symMI, class: atomOrd, upright: true},
	"blacksquare":    {text: "■", tag: symMI, class: atomOrd, upright: true},
	"lozenge":        {text: "◊", tag: symMI, class: atomOrd, upright: true},
	"Diamond":        {text: "◊", tag: symMI, class: atomOrd, upright: true},
	"blacklozenge":   {text: "⧫", tag: symMI, class: atomOrd, upright: true},
	"surd":           {text: "√", tag: symMO, class: atomOrd, nonStretchy: true},
	"prime":          {text: "′", tag: symMO, class: atomOrd},
	"backprime":      {text: "‵", tag: symMO, class: atomOrd},
	"natural":        {text: "♮", tag: symMI, class: atomOrd, upright: true},
	"flat":           {text: "♭", tag: symMI, class: atomOrd, upright: true},
	"sharp":          {text: "♯", tag: symMI, class: atomOrd, upright: true},
	"clubsuit":       {text: "♣", tag: symMI, class: atomOrd, upright: true},
	"diamondsuit":    {text: "♢", tag: symMI, class: atomOrd, upright: true},
	"heartsuit":      {text: "♡", tag: symMI, class: atomOrd, upright: true},
	"spadesuit":      {text: "♠", tag: symMI, class: atomOrd, upright: true},
	"checkmark":      {text: "✓", tag: symMI, class: atomOrd, upright: true},
	"maltese":        {text: "✠", tag: symMI, class: atomOrd, upright: true},
	"degree":         {text: "°", tag: symMO, class: atomOrd},
	"dots":           {text: "…", tag: symMO, class: atomInner},
	"ldots":          {text: "…", tag: symMO, class: atomInner},
	"mathellipsis":   {text: "…", tag: symMO, class: atomInner},
	"cdots":          {text: "⋯", tag: symMO, class: atomInner},
	"vdots":          {text: "⋮", tag: symMO, class: atomOrd},
	"ddots":          {text: "⋱", tag: symMO, class: atomInner},
	"iddots":         {text: "⋰", tag: symMO, class: atomInner},
	"%":              {text: "%", tag: symMO, class: atomOrd},
	"$":              {text: "$", tag: symMI, class: atomOrd, upright: true},
	"#":              {text: "#", tag: symMI, class: atomOrd, upright: true},
	"&":              {text: "&", tag: symMI, class: atomOrd, upright: true},
	"_":              {text: "_", tag: symMI, class: atomOrd, upright: true},

	// Large symbol operators (mathop)
	"sum":       {text: "∑", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"prod":      {text: "∏", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"coprod":    {text: "∐", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigcap":    {text: "⋂", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigcup":    {text: "⋃", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigsqcup":  {text: "⨆", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigvee":    {text: "⋁", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigwedge":  {text: "⋀", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigoplus":  {text: "⨁", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigotimes": {text: "⨂", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"bigodot":   {text: "⨀", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"biguplus":  {text: "⨄", tag: symMO, class: atomOp, largeop: true, movablelimits: true},
	"int":       {text: "∫", tag: symMO, class: atomOp, largeop: true, nonStretchy: true},
	"iint":      {text: "∬", tag: symMO, class: atomOp, largeop: true, nonStretchy: true},
	"iiint":     {text: "∭", tag: symMO, class: atomOp, largeop: true, nonStretchy: true},
	"iiiint":    {text: "⨌", tag: symMO, class: atomOp, largeop: true, nonStretchy: true},
	"oint":      {text: "∮", tag: symMO, class: atomOp, largeop: true, nonStretchy: true},
	"oiint":     {text: "∯", tag: symMO, class: atomOp, largeop: true, nonStretchy: true},
	"oiiint":    {text: "∰", tag: symMO, class: atomOp, largeop: true, nonStretchy: true},
	"smallint":  {text: "∫", tag: symMO, class: atomOp, nonStretchy: true},

	// Named word operators (mathop)
	"lim":     {text: "lim", tag: symMO, class: atomOp, movablelimits: true},
	"limsup":  {text: "lim\u2009sup", tag: symMO, class: atomOp, movablelimits: true},
	"liminf":  {text: "lim\u2009inf", tag: symMO, class: atomOp, movablelimits: true},
	"injlim":  {text: "inj\u2009lim", tag: symMO, class: atomOp, movablelimits: true},
	"projlim": {text: "proj\u2009lim", tag: symMO, class: atomOp, movablelimits: true},
	"max":     {text: "max", tag: symMO, class: atomOp, movablelimits: true},
	"min":     {text: "min", tag: symMO, class: atomOp, movablelimits: true},
	"sup":     {text: "sup", tag: symMO, class: atomOp, movablelimits: true},
	"inf":     {text: "inf", tag: symMO, class: atomOp, movablelimits: true},
	"det":     {text: "det", tag: symMO, class: atomOp, movablelimits: true},
	"Pr":      {text: "Pr", tag: symMO, class: atomOp, movablelimits: true},
	"gcd":     {text: "gcd", tag: symMO, class: atomOp, movablelimits: true},
	"sin":     {text: "sin", tag: symMI, class: atomOp, upright: true},
	"cos":     {text: "cos", tag: symMI, class: atomOp, upright: true},
	"tan":     {text: "tan", tag: symMI, class: atomOp, upright: true},
	"cot":     {text: "cot", tag: symMI, class: atomOp, upright: true},
	"sec":     {text: "sec", tag: symMI, class: atomOp, upright: true},
	"csc":     {text: "csc", tag: symMI, class: atomOp, upright: true},
	"sinh":    {text: "sinh", tag: symMI, class: atomOp, upright: true},
	"cosh":    {text: "cosh", tag: symMI, class: atomOp, upright: true},
	"tanh":    {text: "tanh", tag: symMI, class: atomOp, upright: true},
	"coth":    {text: "coth", tag: symMI, class: atomOp, upright: true},
	"arcsin":  {text: "arcsin", tag: symMI, class: atomOp, upright: true},
	"arccos":  {text: "arccos", tag: symMI, class: atomOp, upright: true},
	"arctan":  {text: "arctan", tag: symMI, class: atomOp, upright: true},
	"ln":      {text: "ln", tag: symMI, class: atomOp, upright: true},
	"log":     {text: "log", tag: symMI, class: atomOp, upright: true},
	"lg":      {text: "lg", tag: symMI, class: atomOp, upright: true},
	"exp":     {text: "exp", tag: symMI, class: atomOp, upright: true},
	"ker":     {text: "ker", tag: symMI, class: atomOp, upright: true},
	"dim":     {text: "dim", tag: symMI, class: atomOp, upright: true},
	"hom":     {text: "hom", tag: symMI, class: atomOp, upright: true},
	"arg":     {text: "arg", tag: symMI, class: atomOp, upright: true},
	"deg":     {text: "deg", tag: symMI, class: atomOp, upright: true},
	"bmod":    {text: "mod", tag: symMO, class: atomBin},

	// Binary operators (mathbin)
	"pm":              {text: "±", tag: symMO, class: atomBin},
	"mp":              {text: "∓", tag: symMO, class: atomBin},
	"times":           {text: "×", tag: symMO, class: atomBin},
	"div":             {text: "÷", tag: symMO, class: atomBin},
	"cdot":            {text: "⋅", tag: symMO, class: atomBin},
	"ast":             {text: "∗", tag: symMO, class: atomBin},
	"star":            {text: "⋆", tag: symMO, class: atomBin},
	"circ":            {text: "∘", tag: symMO, class: atomBin},
	"bullet":          {text: "∙", tag: symMO, class: atomBin},
	"oplus":           {text: "⊕", tag: symMO, class: atomBin},
	"ominus":          {text: "⊖", tag: symMO, class: atomBin},
	"otimes":          {text: "⊗", tag: symMO, class: atomBin},
	"oslash":          {text: "⊘", tag: symMO, class: atomBin},
	"odot":            {text: "⊙", tag: symMO, class: atomBin},
	"cap":             {text: "∩", tag: symMO, class: atomBin},
	"cup":             {text: "∪", tag: symMO, class: atomBin},
	"uplus":           {text: "⊎", tag: symMO, class: atomBin},
	"sqcap":           {text: "⊓", tag: symMO, class: atomBin},
	"sqcup":           {text: "⊔", tag: symMO, class: atomBin},
	"vee":             {text: "∨", tag: symMO, class: atomBin},
	"lor":             {text: "∨", tag: symMO, class: atomBin},
	"wedge":           {text: "∧", tag: symMO, class: atomBin},
	"land":            {text: "∧", tag: symMO, class: atomBin},
	"setminus":        {text: "∖", tag: symMO, class: atomBin},
	"smallsetminus":   {text: "∖", tag: symMO, class: atomBin},
	"wr":              {text: "≀", tag: symMO, class: atomBin},
	"diamond":         {text: "⋄", tag: symMO, class: atomBin},
	"bigtriangleup":   {text: "△", tag: symMO, class: atomBin},
	"bigtriangledown": {text: "▽", tag: symMO, class: atomBin},
	"triangleleft":    {text: "◁", tag: symMO, class: atomBin},
	"triangleright":   {text: "▷", tag: symMO, class: atomBin},
	"amalg":           {text: "⨿", tag: symMO, class: atomBin},
	"dagger":          {text: "†", tag: symMO, class: atomBin},
	"ddagger":         {text: "‡", tag: symMO, class: atomBin},
	"ltimes":          {text: "⋉", tag: symMO, class: atomBin},
	"rtimes":          {text: "⋊", tag: symMO, class: atomBin},
	"boxplus":         {text: "⊞", tag: symMO, class: atomBin},
	"boxminus":        {text: "⊟", tag: symMO, class: atomBin},
	"boxtimes":        {text: "⊠", tag: symMO, class: atomBin},
	"boxdot":          {text: "⊡", tag: symMO, class: atomBin},
	"intercal":        {text: "⊺", tag: symMO, class: atomBin},
	"divideontimes":   {text: "⋇", tag: symMO, class: atomBin},
	"circledast":      {text: "⊛", tag: symMO, class: atomBin},
	"circledcirc":     {text: "⊚", tag: symMO, class: atomBin},
	"circleddash":     {text: "⊝", tag: symMO, class: atomBin},
	"And":             {text: "&", tag: symMO, class: atomBin},

	// Relations & Arrows (mathrel)
	"le":                 {text: "≤", tag: symMO, class: atomRel},
	"leq":                {text: "≤", tag: symMO, class: atomRel},
	"ge":                 {text: "≥", tag: symMO, class: atomRel},
	"geq":                {text: "≥", tag: symMO, class: atomRel},
	"leqslant":           {text: "⩽", tag: symMO, class: atomRel},
	"geqslant":           {text: "⩾", tag: symMO, class: atomRel},
	"neq":                {text: "≠", tag: symMO, class: atomRel},
	"ne":                 {text: "≠", tag: symMO, class: atomRel},
	"equiv":              {text: "≡", tag: symMO, class: atomRel},
	"approx":             {text: "≈", tag: symMO, class: atomRel},
	"sim":                {text: "∼", tag: symMO, class: atomRel},
	"simeq":              {text: "≃", tag: symMO, class: atomRel},
	"cong":               {text: "≅", tag: symMO, class: atomRel},
	"propto":             {text: "∝", tag: symMO, class: atomRel},
	"asymp":              {text: "≍", tag: symMO, class: atomRel},
	"doteq":              {text: "≐", tag: symMO, class: atomRel},
	"triangleq":          {text: "≜", tag: symMO, class: atomRel},
	"coloneqq":           {text: "≔", tag: symMO, class: atomRel},
	"coloneq":            {text: "≔", tag: symMO, class: atomRel},
	"eqqcolon":           {text: "≕", tag: symMO, class: atomRel},
	"ll":                 {text: "≪", tag: symMO, class: atomRel},
	"gg":                 {text: "≫", tag: symMO, class: atomRel},
	"lll":                {text: "⋘", tag: symMO, class: atomRel},
	"ggg":                {text: "⋙", tag: symMO, class: atomRel},
	"prec":               {text: "≺", tag: symMO, class: atomRel},
	"succ":               {text: "≻", tag: symMO, class: atomRel},
	"preceq":             {text: "⪯", tag: symMO, class: atomRel},
	"succeq":             {text: "⪰", tag: symMO, class: atomRel},
	"subset":             {text: "⊂", tag: symMO, class: atomRel},
	"supset":             {text: "⊃", tag: symMO, class: atomRel},
	"subseteq":           {text: "⊆", tag: symMO, class: atomRel},
	"supseteq":           {text: "⊇", tag: symMO, class: atomRel},
	"subsetneq":          {text: "⊊", tag: symMO, class: atomRel},
	"supsetneq":          {text: "⊋", tag: symMO, class: atomRel},
	"nsubseteq":          {text: "⊈", tag: symMO, class: atomRel},
	"nsupseteq":          {text: "⊉", tag: symMO, class: atomRel},
	"sqsubset":           {text: "⊏", tag: symMO, class: atomRel},
	"sqsupset":           {text: "⊐", tag: symMO, class: atomRel},
	"sqsubseteq":         {text: "⊑", tag: symMO, class: atomRel},
	"sqsupseteq":         {text: "⊒", tag: symMO, class: atomRel},
	"in":                 {text: "∈", tag: symMO, class: atomRel},
	"ni":                 {text: "∋", tag: symMO, class: atomRel},
	"owns":               {text: "∋", tag: symMO, class: atomRel},
	"notin":              {text: "∉", tag: symMO, class: atomRel},
	"vdash":              {text: "⊢", tag: symMO, class: atomRel},
	"dashv":              {text: "⊣", tag: symMO, class: atomRel},
	"models":             {text: "⊨", tag: symMO, class: atomRel},
	"vDash":              {text: "⊨", tag: symMO, class: atomRel},
	"Vdash":              {text: "⊩", tag: symMO, class: atomRel},
	"nvdash":             {text: "⊬", tag: symMO, class: atomRel},
	"nvDash":             {text: "⊭", tag: symMO, class: atomRel},
	"perp":               {text: "⊥", tag: symMO, class: atomRel},
	"mid":                {text: "∣", tag: symMO, class: atomRel, nonStretchy: true},
	"parallel":           {text: "∥", tag: symMO, class: atomRel, nonStretchy: true},
	"nmid":               {text: "∤", tag: symMO, class: atomRel},
	"nparallel":          {text: "∦", tag: symMO, class: atomRel},
	"nleq":               {text: "≰", tag: symMO, class: atomRel},
	"ngeq":               {text: "≱", tag: symMO, class: atomRel},
	"nless":              {text: "≮", tag: symMO, class: atomRel},
	"ngtr":               {text: "≯", tag: symMO, class: atomRel},
	"bowtie":             {text: "⋈", tag: symMO, class: atomRel},
	"smile":              {text: "⌣", tag: symMO, class: atomRel, nonStretchy: true},
	"frown":              {text: "⌢", tag: symMO, class: atomRel, nonStretchy: true},
	"therefore":          {text: "∴", tag: symMO, class: atomRel},
	"because":            {text: "∵", tag: symMO, class: atomRel},
	"to":                 {text: "→", tag: symMO, class: atomRel, nonStretchy: true},
	"rightarrow":         {text: "→", tag: symMO, class: atomRel, nonStretchy: true},
	"gets":               {text: "←", tag: symMO, class: atomRel, nonStretchy: true},
	"leftarrow":          {text: "←", tag: symMO, class: atomRel, nonStretchy: true},
	"leftrightarrow":     {text: "↔", tag: symMO, class: atomRel, nonStretchy: true},
	"Rightarrow":         {text: "⇒", tag: symMO, class: atomRel, nonStretchy: true},
	"Leftarrow":          {text: "⇐", tag: symMO, class: atomRel, nonStretchy: true},
	"Leftrightarrow":     {text: "⇔", tag: symMO, class: atomRel, nonStretchy: true},
	"iff":                {text: "⟺", tag: symMO, class: atomRel, nonStretchy: true},
	"implies":            {text: "⟹", tag: symMO, class: atomRel, nonStretchy: true},
	"impliedby":          {text: "⟸", tag: symMO, class: atomRel, nonStretchy: true},
	"mapsto":             {text: "↦", tag: symMO, class: atomRel, nonStretchy: true},
	"longmapsto":         {text: "⟼", tag: symMO, class: atomRel, nonStretchy: true},
	"longrightarrow":     {text: "⟶", tag: symMO, class: atomRel, nonStretchy: true},
	"longleftarrow":      {text: "⟵", tag: symMO, class: atomRel, nonStretchy: true},
	"longleftrightarrow": {text: "⟷", tag: symMO, class: atomRel, nonStretchy: true},
	"Longrightarrow":     {text: "⟹", tag: symMO, class: atomRel, nonStretchy: true},
	"Longleftarrow":      {text: "⟸", tag: symMO, class: atomRel, nonStretchy: true},
	"Longleftrightarrow": {text: "⟺", tag: symMO, class: atomRel, nonStretchy: true},
	"uparrow":            {text: "↑", tag: symMO, class: atomRel, nonStretchy: true},
	"downarrow":          {text: "↓", tag: symMO, class: atomRel, nonStretchy: true},
	"updownarrow":        {text: "↕", tag: symMO, class: atomRel, nonStretchy: true},
	"Uparrow":            {text: "⇑", tag: symMO, class: atomRel, nonStretchy: true},
	"Downarrow":          {text: "⇓", tag: symMO, class: atomRel, nonStretchy: true},
	"Updownarrow":        {text: "⇕", tag: symMO, class: atomRel, nonStretchy: true},
	"nearrow":            {text: "↗", tag: symMO, class: atomRel, nonStretchy: true},
	"searrow":            {text: "↘", tag: symMO, class: atomRel, nonStretchy: true},
	"swarrow":            {text: "↙", tag: symMO, class: atomRel, nonStretchy: true},
	"nwarrow":            {text: "↖", tag: symMO, class: atomRel, nonStretchy: true},
	"hookrightarrow":     {text: "↪", tag: symMO, class: atomRel, nonStretchy: true},
	"hookleftarrow":      {text: "↩", tag: symMO, class: atomRel, nonStretchy: true},
	"rightharpoonup":     {text: "⇀", tag: symMO, class: atomRel, nonStretchy: true},
	"rightharpoondown":   {text: "⇁", tag: symMO, class: atomRel, nonStretchy: true},
	"leftharpoonup":      {text: "↼", tag: symMO, class: atomRel, nonStretchy: true},
	"leftharpoondown":    {text: "↽", tag: symMO, class: atomRel, nonStretchy: true},
	"rightleftharpoons":  {text: "⇌", tag: symMO, class: atomRel, nonStretchy: true},
	"leftrightharpoons":  {text: "⇋", tag: symMO, class: atomRel, nonStretchy: true},
	"twoheadrightarrow":  {text: "↠", tag: symMO, class: atomRel, nonStretchy: true},
	"rightarrowtail":     {text: "↣", tag: symMO, class: atomRel, nonStretchy: true},
	"leadsto":            {text: "⇝", tag: symMO, class: atomRel, nonStretchy: true},
	"nrightarrow":        {text: "↛", tag: symMO, class: atomRel},
	"nleftarrow":         {text: "↚", tag: symMO, class: atomRel},
	"nRightarrow":        {text: "⇏", tag: symMO, class: atomRel},
	"nLeftarrow":         {text: "⇍", tag: symMO, class: atomRel},
	"nleftrightarrow":    {text: "↮", tag: symMO, class: atomRel},
	"nLeftrightarrow":    {text: "⇎", tag: symMO, class: atomRel},

	// Delimiters (non-stretchy when bare; stretchy when used with \left/\right/\big)
	"{":         {text: "{", tag: symMO, class: atomOpen, nonStretchy: true},
	"lbrace":    {text: "{", tag: symMO, class: atomOpen, nonStretchy: true},
	"}":         {text: "}", tag: symMO, class: atomClose, nonStretchy: true},
	"rbrace":    {text: "}", tag: symMO, class: atomClose, nonStretchy: true},
	"langle":    {text: "⟨", tag: symMO, class: atomOpen, nonStretchy: true},
	"rangle":    {text: "⟩", tag: symMO, class: atomClose, nonStretchy: true},
	"lceil":     {text: "⌈", tag: symMO, class: atomOpen, nonStretchy: true},
	"rceil":     {text: "⌉", tag: symMO, class: atomClose, nonStretchy: true},
	"lfloor":    {text: "⌊", tag: symMO, class: atomOpen, nonStretchy: true},
	"rfloor":    {text: "⌋", tag: symMO, class: atomClose, nonStretchy: true},
	"lvert":     {text: "|", tag: symMO, class: atomOpen, nonStretchy: true, zeroSpace: true},
	"rvert":     {text: "|", tag: symMO, class: atomClose, nonStretchy: true, zeroSpace: true},
	"lVert":     {text: "‖", tag: symMO, class: atomOpen, nonStretchy: true, zeroSpace: true},
	"rVert":     {text: "‖", tag: symMO, class: atomClose, nonStretchy: true, zeroSpace: true},
	"|":         {text: "‖", tag: symMO, class: atomOrd, nonStretchy: true, zeroSpace: true},
	"Vert":      {text: "‖", tag: symMO, class: atomOrd, nonStretchy: true, zeroSpace: true},
	"vert":      {text: "|", tag: symMO, class: atomOrd, nonStretchy: true, zeroSpace: true},
	"backslash": {text: `\`, tag: symMO, class: atomOrd, nonStretchy: true},
	"ulcorner":  {text: "⌜", tag: symMO, class: atomOpen, nonStretchy: true},
	"urcorner":  {text: "⌝", tag: symMO, class: atomClose, nonStretchy: true},
	"llcorner":  {text: "⌞", tag: symMO, class: atomOpen, nonStretchy: true},
	"lrcorner":  {text: "⌟", tag: symMO, class: atomClose, nonStretchy: true},

	// Punctuation
	"colon": {text: ":", tag: symMO, class: atomPunct},
}

// delimiterTable maps valid \left / \right / \middle / \big delimiter tokens to their glyph text.
// "." maps to "" (null delimiter).
var delimiterTable = map[string]string{
	"(":           "(",
	")":           ")",
	"[":           "[",
	"]":           "]",
	"<":           "⟨",
	">":           "⟩",
	"|":           "|",
	"/":           "/",
	".":           "",
	"{":           "{",
	"}":           "}",
	"lbrace":      "{",
	"rbrace":      "}",
	"lbrack":      "[",
	"rbrack":      "]",
	"langle":      "⟨",
	"rangle":      "⟩",
	"lceil":       "⌈",
	"rceil":       "⌉",
	"lfloor":      "⌊",
	"rfloor":      "⌋",
	"lvert":       "|",
	"rvert":       "|",
	"vert":        "|",
	"|_ctrl":      "‖",
	"lVert":       "‖",
	"rVert":       "‖",
	"Vert":        "‖",
	"backslash":   `\`,
	"uparrow":     "↑",
	"downarrow":   "↓",
	"updownarrow": "↕",
	"Uparrow":     "⇑",
	"Downarrow":   "⇓",
	"Updownarrow": "⇕",
	"ulcorner":    "⌜",
	"urcorner":    "⌝",
	"llcorner":    "⌞",
	"lrcorner":    "⌟",
}

// negatedSymbolMap maps the target symbol text after \not to its canonical
// precomposed Unicode negated character in STIX Two Math.
var negatedSymbolMap = map[string]string{
	"=": "≠",
	"<": "≮",
	">": "≯",
	"≤": "≰",
	"≥": "≱",
	"⩽": "≰",
	"⩾": "≱",
	"≡": "≢",
	"∼": "≁",
	"≃": "≄",
	"≈": "≉",
	"≅": "≇",
	"≍": "≭",
	"≺": "⊀",
	"≻": "⊁",
	"⪯": "⋠",
	"⪰": "⋡",
	"⊂": "⊄",
	"⊃": "⊅",
	"⊆": "⊈",
	"⊇": "⊉",
	"⊏": "⋢",
	"⊐": "⋣",
	"⊑": "⋤",
	"⊒": "⋥",
	"∈": "∉",
	"∋": "∌",
	"∣": "∤",
	"|": "∤",
	"∥": "∦",
	"‖": "∦",
	"⊢": "⊬",
	"⊨": "⊭",
	"⊩": "⊮",
	"∃": "∄",
	"→": "↛",
	"←": "↚",
	"↔": "↮",
	"⇒": "⇏",
	"⇐": "⇍",
	"⇔": "⇎",
}

type accentSpec struct {
	glyph    string
	under    bool
	stretchy bool
	isAccent bool
}

var accentCommands = map[string]accentSpec{
	"hat":                {glyph: "ˆ", stretchy: false, isAccent: true},
	"widehat":            {glyph: "ˆ", stretchy: true, isAccent: true},
	"check":              {glyph: "ˇ", stretchy: false, isAccent: true},
	"widecheck":          {glyph: "ˇ", stretchy: true, isAccent: true},
	"tilde":              {glyph: "˜", stretchy: false, isAccent: true},
	"widetilde":          {glyph: "˜", stretchy: true, isAccent: true},
	"acute":              {glyph: "´", stretchy: false, isAccent: true},
	"grave":              {glyph: "`", stretchy: false, isAccent: true},
	"dot":                {glyph: "˙", stretchy: false, isAccent: true},
	"ddot":               {glyph: "¨", stretchy: false, isAccent: true},
	"dddot":              {glyph: "⃛", stretchy: false, isAccent: true},
	"breve":              {glyph: "˘", stretchy: false, isAccent: true},
	"bar":                {glyph: "¯", stretchy: false, isAccent: false},
	"mathring":           {glyph: "˚", stretchy: false, isAccent: true},
	"vec":                {glyph: "→", stretchy: false, isAccent: true},
	"overline":           {glyph: "‾", stretchy: true, isAccent: false},
	"underline":          {glyph: "_", under: true, stretchy: true, isAccent: false},
	"overrightarrow":     {glyph: "→", stretchy: true, isAccent: false},
	"overleftarrow":      {glyph: "←", stretchy: true, isAccent: false},
	"overleftrightarrow": {glyph: "↔", stretchy: true, isAccent: false},
	"underrightarrow":    {glyph: "→", under: true, stretchy: true, isAccent: false},
	"underleftarrow":     {glyph: "←", under: true, stretchy: true, isAccent: false},
	"overbrace":          {glyph: "⏞", stretchy: true, isAccent: false},
	"underbrace":         {glyph: "⏟", under: true, stretchy: true, isAccent: false},
	"overbracket":        {glyph: "⎴", stretchy: true, isAccent: false},
	"underbracket":       {glyph: "⎵", under: true, stretchy: true, isAccent: false},
}

type bigDelimSpec struct {
	size  string // em value
	class atomClass
	form  string
}

var bigDelimiterCommands = map[string]bigDelimSpec{
	"big":   {size: "1.2em", class: atomOrd, form: "infix"},
	"bigl":  {size: "1.2em", class: atomOpen, form: "prefix"},
	"bigr":  {size: "1.2em", class: atomClose, form: "postfix"},
	"bigm":  {size: "1.2em", class: atomRel, form: "infix"},
	"Big":   {size: "1.8em", class: atomOrd, form: "infix"},
	"Bigl":  {size: "1.8em", class: atomOpen, form: "prefix"},
	"Bigr":  {size: "1.8em", class: atomClose, form: "postfix"},
	"Bigm":  {size: "1.8em", class: atomRel, form: "infix"},
	"bigg":  {size: "2.4em", class: atomOrd, form: "infix"},
	"biggl": {size: "2.4em", class: atomOpen, form: "prefix"},
	"biggr": {size: "2.4em", class: atomClose, form: "postfix"},
	"biggm": {size: "2.4em", class: atomRel, form: "infix"},
	"Bigg":  {size: "3em", class: atomOrd, form: "infix"},
	"Biggl": {size: "3em", class: atomOpen, form: "prefix"},
	"Biggr": {size: "3em", class: atomClose, form: "postfix"},
	"Biggm": {size: "3em", class: atomRel, form: "infix"},
}

var extensibleArrows = map[string]string{
	"xrightarrow":        "→",
	"xleftarrow":         "←",
	"xleftrightarrow":    "↔",
	"xRightarrow":        "⇒",
	"xLeftarrow":         "⇐",
	"xLeftrightarrow":    "⇔",
	"xhookrightarrow":    "↪",
	"xhookleftarrow":     "↩",
	"xmapsto":            "↦",
	"xrightharpoondown":  "⇁",
	"xrightharpoonup":    "⇀",
	"xleftharpoondown":   "↽",
	"xleftharpoonup":     "↼",
	"xrightleftharpoons": "⇌",
}
