# Would a wrong implementation pass?

The question asked of a check, or of the test that carries it out: does a
wrong implementation fail it? A check that passes an implementation which
violates its criterion proves nothing about the criterion. Of each criterion
read, with its check, or the check or smoke check its `same_as` names, or the
test written for it, try to write an implementation that passes the check and
violates the criterion. Ask:

1. A value the criterion states (a default, a limit, a constant, a message):
   is it asserted against the value the production code uses, not one the
   test sets itself?
2. A limit: are both sides asserted, at the limit and one past it?
3. A condition with alternatives ("A or B", a list): is each alternative
   exercised?
4. An assertion that something is absent, refused or not called: does the
   same setup also show it present where the criterion says it is?
5. A `same_as`: does the named check assert this criterion's `contract`?
6. Does the check assert what a caller sees, or an exact invocation
   (arguments, call order) the criterion does not require?
7. A stand-in for an external program or service: is the stand-in held to
   the real program's recorded output?
8. A smoke check: do its `real_components` go through the production wiring
   and defaults?

## The counterexample

What answers the question is a **counterexample**: the wrong implementation,
in 1 to 300 characters, that passes the check (or the test) and violates the
criterion. Name the code it would be, not the gap in general: "returns the
default for every input", "refuses the sixth retry and also the fifth". A
gap you cannot name an implementation for is not shown, and is not raised
as one.
