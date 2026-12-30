# Trait method source projection

PHPStan analyses trait method bodies in active consuming class contexts,
not once per trait declaration and not once per inherited class. This
separate, opt-in projection extracts immutable source-owned class/trait/use
group and method locations from the lossless CST without retaining ASTs. Nontrait classes with no direct trait use do not allocate method metadata; nested consumers are still visited.
It is not yet connected to production analysis, symbol resolution,
incremental indexing, or diagnostic publication.

The source fixture oracle uses PHPStan 2.4.1 at stock levels 0 and 10 and
compares originating file/line plus consuming class context and multiplicity.
It covers direct and transitive imports, aliases and precedence, own method
overrides (including an alias surviving an override), inherited-only classes,
anonymous consuming classes, diamond duplicate routes and cross-file
attribution. Each triggering oracle fixture places its strict-types declaration on the
originating method's starting line. The comparison filters just that explicit
marker while asserting the clean overriding method still appears in the
projection, independently of the still-partial strict-types rule.

One route emits one source-method context even if both its original and
alias names survive. Diamond paths remain separate. Unknown, cyclic,
duplicate or unresolved conflicting definitions are incomplete, never
claimed exhaustive. Graph indexing is separate from diagnostic eligibility: scanned dependencies
participate in resolution, but a nonnil analysed target set emits a method
context only when **both** physical source and consuming class file are
selected. Stock PHPStan 2.4.1 trait-only and consumer-only scanFiles controls
are quiet; co-selecting both yields the exact two contextual findings. A nil
set analyses all supplied files. Physical source and consumer remain distinct.

Before production use, integrate compact metadata with streaming and
incremental contributions, determine incremental invalidation semantics,
handle abstract methods/property hooks/trait properties and constants,
nested trait-context declarations, ambiguous/invalid adaptation behavior and
all required source positions. Confirm those branches independently against
stock reference evidence. No rule-coverage ledger count changes here.
