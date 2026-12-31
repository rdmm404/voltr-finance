# How an agent uses it

What to run for goals and forecasts. The cash commands are in `add-cash-position`. The agent's own skill isn't changed here. Amounts and names are invented.

## "How's the trip coming along?"

`voltr-finance goals list` gives what's saved, the target, and when each goal is funded and bought. If `saved` is `null`, the amount isn't known: say that, don't estimate it.

## "What if I get a 10% raise in March?"

```bash
voltr-finance forecast --change "salary.raise percent=10 from=2027-03" --format text
voltr-finance forecast changes              # every kind of change, with an example
voltr-finance forecast sensitivity --format text   # what moves the goals most
```

Nothing is saved. To keep one: `voltr-finance scenarios save "Raise" --change "salary.raise percent=10 from=2027-03"`, then `forecast --scenario Raise` or `forecast compare Raise "New job"`.

Repeat what `assumptions` lists: the answer is only as good as those figures. If `status` is `needs_update`, say the forecast is rough and ask for what `reasons` lists. Pass on `cautions` too.

## The plan itself changed

- One goal: `goals edit`, `goals reorder`, `goals finish`.
- Several things at once: `plan export`, edit the document, `plan apply --input plan.json --dry-run`, show the owner the list of changes, then apply it without `--dry-run`.
- "What changed since last month?": `plan baseline since --format text`. Voltr saves a baseline each month and before a change to the plan.
- `plan actuals` shows where reality differs from a baseline.

## Rules worth keeping in the agent's skill

- Use `--hide-private` for anything someone else will read, and never share `plan export`.
- Say when a forecast rests on rough figures.
