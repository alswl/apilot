# Workbench button review

Record the intended roles before sampling. Score interaction and in-page sizing independently.

## Manual role checks

- In one decision group use at most one solid Accent button. Use Confirm for the main constructive action such as Create or Save. Keep equivalent actions neutral. Use Action for Cancel, Keep and secondary operations.
- Use Destructive for the final irreversible step. Pair explicit consequences such as Delete conversation with a safe way back. Use Danger ink and outline on Surface. Keep safe default focus and verify Return cannot silently authorize deletion. Opening a confirmation is a separate step.
- Align paired text controls at 30 pt high with a minimum 64 pt width, 9 pt corner radius, 12 pt horizontal padding and 8 pt gap. Allow longer labels to grow. Check translated copy for clipping at the narrowest layout. Keep native system controls intact.
- Keep selection on segmented controls, tinted filters and toggles. For icon-only actions inspect a 28 × 28 pt minimum hit area, accessible name, tooltip and 3:1 symbol contrast in enabled states. Verify Tab order, visible focus, Escape, VoiceOver, busy state and duplicate submission independently. Record failures even when the automated subtotal passes.

## Paired text control score

Freeze the decision groups and intended roles before editing. Record each source location and actual constructor. For a group with more actions, disclose the sampled pair and manually inspect the remaining actions. Compare the same labels, renderer and appearances. Each group receives five equal checks. Every applicable sample must pass a check to earn its 20 points.

| Check | Pass rule |
|---|---|
| Role | Both constructors match the intended secondary and forward or destructive roles |
| Geometry | Both at least 64 pt wide, 30 ± 1 pt high, height spread at most 0.5 pt |
| Contrast | At least 4.5:1 text against face in every enabled state |
| Feedback | Rest, hover and press have distinct rendered color pairs |
| Activation | Enabled click fires, disabled click does nothing and disabled appearance differs from rest |

Run `python3 scripts/score-buttons.py samples.json > scores.json` from this skill. Use one JSON array of records. Each unique page or decision ID needs both buttons in light and dark. An example record follows.

```json
{"page":"edit","source":"editor.go:42","label":"Save","expected":"Confirm","actual":"Confirm","dark":false,"width":64,"height":30,"states":[["b5472e","ffffff"],["9e3822","ffffff"],["8c2f1f","ffffff"],["daa396","edd1cb"]],"enabledClick":true,"disabledClick":false}
```

Use MyGo Tester with ApplyTheme and the production constructor in an isolated row. After layout capture LayoutBounds in pt and sample the rendered button face and solid glyph interior as six-digit sRGB hex pairs, in rest, hover, pressed and disabled order. Exclude borders, focus rings and antialiased edges. Press and release the same target in enabled and disabled modes. Verify ambiguous pixels against tokens. Keep raw evidence private. Missing groups or incomplete measurements remain pending and block a complete score. Check identical group lists across runs. Average group scores equally. State the tested scope. This probe measures shared controls separately from parent layout, runtime permissions and native accessibility.

## Intrinsic sizing in page layouts

Verify that commands keep their natural width in columns, empty results, inline references and dialog footers. Record the purpose of any intentional equal-width group before measurement. Classify selectable rows separately. A full-width picker option qualifies as a row only if the entire row selects the value.

The following thresholds belong to Apilot. In the native page, wait for a settled frame and read each shared control's LayoutBounds in points. Bind the sample to its own window. Measure unwrapped text with Context.MeasureText using the actual localized label, font and size. Collect each action, confirmation, destructive action, soft filter, icon, text link and navigation row, including repeated labels. Keep the fixture, theme and viewport identical across versions. Exclude non-command cards, segmented controls and system form fields from this score.

| Kind | Expected width in pt | Allowed difference |
|---|---|---|
| action | max(64, title + 24 padding + visible border widths) | 3 pt |
| filter | 13 pt text + 18 padding and border + 22 if using a symbol | 3 pt |
| link | 13 pt text advance | 3 pt |
| icon | 32 | 1 pt |
| navigation | intentionally stretches in the rail | check 32 pt height within 1 pt |

Check horizontal window bounds within 1 pt, minimum hit area 28 × 28 pt and action/icon height 30 ± 1 pt. Inspect text clipping, scroll reachability and focus separately. A default page alone can miss the issue. Include management with a sync log, AI provider with removal confirmation and instructions, component gallery with an empty search and combined examples.

Use the SCENES map in the scorer and the shared page plan from score-scroll.py. Save one nonempty JSON array per window as `<locale>-<width>x<height>-<scene>.json` in a private evidence directory. A sample row follows. Want is the independently computed intrinsic width. For navigation supply the measured title advance, with a minimum of 28.

```json
[{"Kind":"action","Label":"Close","W":64,"H":30,"X":390,"Y":212,"Want":64}]
```

For an **intentional equal-width group**, assign the same nonempty `Group` to at least two peer text actions in one snapshot. Keep ordinary actions ungrouped. Exclude icons, split arrows, navigation and unrelated rows. Measure each `Want` independently with the equal-width constraint removed. Keep the label, font, weight, icon, spacing and border intact.

```json
[
  {"Kind":"action","Group":"decision","Label":"Cancel","X":300,"W":106,"H":30,"Want":65,"Clipped":false},
  {"Kind":"action","Group":"decision","Label":"Save changes","X":414,"W":106,"H":30,"Want":106,"Clipped":false}
]
```

Each group's target is its largest `Want` with a 64 pt minimum. Allow 3 pt either side of that target. A width spread over 1 pt also fails the scene (`unequal`). See `pages[page].groups[case][name]` for the target, spread and members. Report the group once. The usual height, bounds and hit checks still apply to each member.

Use `Clipped: true` for observed clipping, which fails even when widths pass. Only set `false` after verifying the visible text. Omitted or null means unmeasured and leaves the geometry check intact. Report `pages[page].clipping` separately. It counts measured, unmeasured and clipped non-icon controls in available snapshots. Match kind, label, group and multiplicity across versions. If an old snapshot needs group annotation, annotate copies of both versions under the same rule and preserve the original scores.

Run from the lint skill folder.

```sh
python3 scripts/score-button-layout.py "$BASE/data" > "$BASE/score.json"
python3 scripts/score-button-layout.py "$NEXT/data" --before "$BASE/data" > "$NEXT/score.json"
```

A scene passes only when all sampled buttons meet the rules. Each page receives 100 times its passed scene fraction. Average pages equally. A missing or empty scene blocks that page and the total. Reconcile any changed label or count before comparison. Identify pages containing only navigation samples. A zero is a failure in every measured scene, regardless of how many controls caused it. Keep this metric separate from the decision-pair score and the full UI rubric.
