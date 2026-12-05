//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// preferStrategyOrStateOverKindSwitch flags switches with >=3 cases on a struct's
// discriminator field (Kind, Type, Mode, State, StateName, Strategy, Provider),
// while ignoring legitimate switches in tests, factories, parsers, and codecs.
func preferStrategyOrStateOverKindSwitch(m dsl.Matcher) {
	m.Match(
		`switch $sel { case $_: $*_; case $_: $*_; case $_: $*_; $*_ }`,
		`switch $sel { case $_: $*_; case $_: $*_; case $_: $*_; default: $*_ }`,
	).
		Where(
			m["sel"].Text.Matches(`\.(Kind|Type|Mode|State|StateName|Strategy|Provider)$`) &&
				!m.File().Name.Matches(`(_test|factory|parser|codec|decode)\.go$`),
		).
		Report(`GoF Strategy/State: evita ramificar comportamiento con >=3 casos sobre $sel; inyecta una interfaz Strategy o State`)
}

// preferDecoratorOverStringSliceSwitch flags loops over []string that switch on
// string options (classic stringly-typed condiment/middleware/filter anti-pattern),
// ignoring CLI/flag parsers and tests.
func preferDecoratorOverStringSliceSwitch(m dsl.Matcher) {
	m.Match(`for $_, $item := range $xs { switch $item { case $_: $*_; case $_: $*_; $*_ } }`).
		Where(
			m["xs"].Type.Is(`[]string`) &&
				!m.File().Name.Matches(`(_test|cli|flags|parser)\.go$`),
		).
		Report(`GoF Decorator: evita listas []string ($xs) interpretadas con switch; envuelve una interfaz común con decoradores componibles`)
}

// preferSyncOnceForSingleton flags non-thread-safe lazy singleton initialization
// (`if instance == nil { instance = &T{...} }`) and prescribes sync.Once.
func preferSyncOnceForSingleton(m dsl.Matcher) {
	m.Match(`if $inst == nil { $inst = &$T{$*_} }`).
		Where(
			m["inst"].Text.Matches(`(?i)(instance|singleton|global|default)`) &&
				!m.File().Name.Matches(`_test\.go$`),
		).
		Report(`GoF Singleton: inicialización perezosa no segura en concurrencia ($inst); usa sync.Once para evitar data races`)
}

// preferObserverOverHardcodedSubscribers flags publishers that notify multiple
// hardcoded concrete subscriber fields sequentially instead of iterating []Observer.
func preferObserverOverHardcodedSubscribers(m dsl.Matcher) {
	m.Match(
		`$s.$a.Update($*args); $s.$b.Update($*args)`,
		`$s.$a.Notify($*args); $s.$b.Notify($*args)`,
	).
		Where(
			m["a"].Text != m["b"].Text &&
				!m.File().Name.Matches(`_test\.go$`),
		).
		Report(`GoF Observer: evita notificar suscriptores concretos hardcodeados ($s.$a y $s.$b); usa una interfaz Observer con Register/Remove`)
}

// preferCommandOverActionSwitch flags switches with >=3 string cases on an
// action/command parameter, ignoring CLI/router/handler/parser dispatchers and tests.
func preferCommandOverActionSwitch(m dsl.Matcher) {
	m.Match(
		`switch $action { case $_: $*_; case $_: $*_; case $_: $*_; $*_ }`,
		`switch $action { case $_: $*_; case $_: $*_; case $_: $*_; default: $*_ }`,
	).
		Where(
			m["action"].Type.Is(`string`) &&
				m["action"].Text.Matches(`(?i)^(action|cmd|command|op|operation)$`) &&
				!m.File().Name.Matches(`(_test|cli|flags|parser|router|handler)\.go$`),
		).
		Report(`GoF Command: evita despachar acciones por string ($action) con >=3 casos; encapsula cada operación en una interfaz Command (Execute/Undo)`)
}

// preferFactoryOverCompositeKeySwitch flags switches on concatenated composite string keys
// (`switch style + ":" + kind`) used to instantiate variants inline instead of a Factory Method.
func preferFactoryOverCompositeKeySwitch(m dsl.Matcher) {
	m.Match(`switch $a + $sep + $b { $*_ }`).
		Where(
			m["sep"].Text.Matches(`^"[:/|-]"$`) &&
				!m.File().Name.Matches(`(_test|factory|parser|router)\.go$`),
		).
		Report(`GoF Factory Method: evita switch sobre claves compuestas ($a + $sep + $b); inyecta una interfaz Factory por familia/estilo`)
}

// preferPolymorphismOverAnyTypeSwitch flags type-switches on `any`/`interface{}` with >=2
// concrete cases in domain logic (classic missing Adapter or Composite), while ignoring
// codecs, parsers, JSON/format helpers, and tests.
func preferPolymorphismOverAnyTypeSwitch(m dsl.Matcher) {
	m.Match(
		`switch $_ := $x.(type) { case $_: $*_; case $_: $*_; $*_ }`,
		`switch $_ := $x.(type) { case $_: $*_; case $_: $*_; default: $*_ }`,
	).
		Where(
			!m.File().Name.Matches(`(_test|codec|parser|json|decode|encode|format|reflect)\.go$`),
		).
		Report(`GoF Adapter/Composite: evita type-switch sobre any ($x) en lógica de dominio; unifica tras una interfaz común (Adapter o Composite)`)
}
