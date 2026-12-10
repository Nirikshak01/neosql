package openuitui

// NodeKind identifies the AST node type in OpenUI Lang.
type NodeKind int

const (
	KindNull NodeKind = iota
	KindBool
	KindNumber
	KindString
	KindArray
	KindObject
	KindCall
	KindRef
	KindVarRef
	KindMember
	KindIndex
	KindBinOp
)

// Node is a parsed OpenUI Lang expression.
type Node struct {
	Kind   NodeKind
	Bool   bool
	Num    float64
	Str    string
	Items  []Node
	Fields map[string]Node
	Name   string // component/builtin name for KindCall, identifier for KindRef/KindVarRef, field for KindMember
	Args   []Node // positional args for KindCall
	Target *Node  // base expression for KindMember / KindIndex
	Index  *Node  // index expression for KindIndex
	Op     string // operator for KindBinOp
	Left   *Node  // left operand for KindBinOp
	Right  *Node  // right operand for KindBinOp
}

// Program is the result of streaming-parsing an OpenUI Lang document.
type Program struct {
	Bindings   map[string]Node // identifier -> expression
	Vars       map[string]Node // $var -> expression
	Order      []string        // statement definition order
	Unresolved []string        // referenced identifiers not yet defined (streaming)
	Partial    bool            // true if trailing input was incomplete
}
