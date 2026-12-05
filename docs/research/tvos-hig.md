# tvOS HIG: rules for the rux next TV components

Research for the TV component set in `/next` (branch `ui-next-tvos`, built on the HIG layer of
#99). Sources are Apple's Human Interface Guidelines, read on 2026-12-05 from
developer.apple.com/design/human-interface-guidelines. The components follow the guidelines'
principles and metrics. They don't use Apple's assets, SF Symbols, SF fonts or layered images: the
system font stack and the project's own icon set stand in for them, and parallax is drawn with CSS
transforms on the project's own card art.

Points (pt) on Apple TV map 1:1 to the 1920×1080 canvas. The TV components size everything in
**canvas units** (`--u` = 1/1920 of the TV screen's width, via container query units), so a design
measured in points renders the same on a 1920 px TV browser, on a TV browser with a 960 px CSS
viewport, and in a small preview in the gallery.

## What the guidelines say

### Designing for tvOS
<https://developer.apple.com/design/human-interface-guidelines/designing-for-tvos>
- People sit "often 8 feet or more" away. Content must be "clear, legible, and captivating from
  across the room."
- "Embrace the tvOS focus system", which should "gently highlight and expand onscreen items."
- Use "edge-to-edge artwork, subtle and fluid animations."

### Layout
<https://developer.apple.com/design/human-interface-guidelines/layout>
- Safe area: "Inset primary content 60 points from the top and bottom … and 80 points from the
  sides", so overscan doesn't hide it.
- "Include appropriate padding between focusable elements". Focused items grow, and must not
  overlap important information.
- The grid has 40 pt horizontal spacing and at least 100 pt vertical spacing at every column
  count. Unfocused item widths are 860 (2 columns), 560 (3), 410 (4), 320 (5), 260 (6), 217 (7),
  184 (8) and 160 (9).
- Keep sizes consistent within a row. Partly offscreen content shows equally on both sides.

### Typography
<https://developer.apple.com/design/human-interface-guidelines/typography>
- tvOS text defaults to 29 pt, with a minimum of 23 pt. The accessibility page gives the same
  figures.
- Text styles (weight, size/leading in pt):

| Style | Weight | Size/leading |
|---|---|---|
| Title 1 | Medium | 76/96 |
| Title 2 | Medium | 57/66 |
| Title 3 | Medium | 48/56 |
| Headline | Medium | 38/46 |
| Subtitle 1 | Regular | 38/46 |
| Callout | Medium | 31/38 |
| Body | Medium | 29/36 |
| Caption 1 | Medium | 25/32 |
| Caption 2 | Medium | 23/30 |

- tvOS has no Large Title, Subheadline or Footnote. Avoid the Ultralight, Thin and Light weights.

### Focus and selection
<https://developer.apple.com/design/human-interface-guidelines/focus-and-selection>
- Focus is how people navigate. A focused item stands out through "elevation to the foreground,
  illumination, and animation". Focusing "often increases its scale", and tvOS "generally uses the
  parallax effect" on it.
- "Make sure that people can bring focus to every element." Moving focus and selecting are
  separate gestures.
- "Avoid changing focus without people's interaction." If the focused item disappears, move focus
  "within one discrete step."
- "Avoid displaying a pointer."
- The [accessibility page](https://developer.apple.com/design/human-interface-guidelines/accessibility)
  sets tvOS controls at 66×66 pt by default and 56×56 pt at minimum.

### Remotes and game controllers
<https://developer.apple.com/design/human-interface-guidelines/remotes>,
<https://developer.apple.com/design/human-interface-guidelines/game-controls>
- Swiping on the clickpad moves focus. Pressing the clickpad "activates a control or an item.
  Navigates deeper."
- Back "in almost all cases, open[s] the parent of the current screen". At the top level, the
  parent is the Home Screen.
- On a game controller, A activates and B cancels or goes back. Every Apple TV has a remote, so
  never require anything else.

### Tab bars
<https://developer.apple.com/design/human-interface-guidelines/tab-bars>
- The tab bar sits at the top of the screen: 68 pt tall, with its top edge 46 pt from the top. It
  is translucent, with only the selected tab opaque. When the bar has focus, the selected tab has
  a shadow.
- "Focus always returns to the tab bar at the top of the page when people press Menu" (Back on
  current remotes).
- The bar scrolls offscreen when a tab has a single main view.

### Top Shelf, lockups and collections
<https://developer.apple.com/design/human-interface-guidelines/top-shelf>,
<https://developer.apple.com/design/human-interface-guidelines/lockups>,
<https://developer.apple.com/design/human-interface-guidelines/collections>
- A lockup is content plus header plus footer, and all three "expand and contract together". The
  types are card, caption button, monogram and poster. Caption buttons tilt in the direction of
  the swipe.
- Top Shelf rows use 16:9 cards (782×440 unfocused, 852×479 focused), squares and posters. That's
  a 1.09× focus scale.
- Leave "adequate space between lockups", and "adequate padding around images" so the focus
  effect is easy to see.

### Images and parallax
<https://developer.apple.com/design/human-interface-guidelines/images>
- "Parallax is designed to be almost unnoticeable." Text belongs in the foreground layer. Keep a
  safe zone, because focused layers are cropped as they scale and move.

### Buttons and alerts
<https://developer.apple.com/design/human-interface-guidelines/buttons>,
<https://developer.apple.com/design/human-interface-guidelines/alerts>
- An alert has "up to three buttons", with the default button "at the top of a stack" and Cancel
  "at the bottom". Pressing Menu/Back cancels it.
- Keep "one or two" prominent buttons per view.

### Full screen and Reduce Motion
<https://developer.apple.com/design/human-interface-guidelines/going-full-screen>,
<https://developer.apple.com/design/human-interface-guidelines/accessibility>
- Apple TV apps "already fill the screen by default". There are no full-screen modes to enter.
- Reduce Motion: reduce "automatic and repetitive animations, including zooming, scaling, and
  peripheral motion". Replace movement with fades, and avoid "animating depth changes".

## Rules the TV components follow

1. **The canvas and overscan.** A `TVScreen` lays its content out on a 1920×1080-unit canvas,
   inset 60 units at the top and bottom and 80 at the sides. Shelves scroll past the side insets
   to the screen's edge, so partly visible cards show equally on both sides.
2. **The type scale.** Text uses the tvOS styles above in canvas units (Body 29, Callout 31,
   Headline 38, Title 3 48, Title 2 57, Title 1 76), with nothing under 23 (Caption 2), in the
   theme's font stack (system fonts by default) at medium weight or heavier.
3. **The grid.** Items are 40 units apart horizontally, and rows at least 100 apart vertically
   (titled rows more). Cards use the grid's widths: small 260 (6 columns), medium 410 (4) and
   large 560 (3). `TVSection` columns use the same 40-unit gutter.
4. **Focus is the cursor.** Every interactive item is a focusable button, at least 66 units tall
   (lists, buttons, tabs). There is no hover-only affordance and no pointer UI. TV designs leave
   out dense controls: text fields, small toggles, sliders, menus and editors.
5. **The focused state.** The focused item lifts: it scales up (1.08 for medium cards, 1.05 large,
   1.1 small, under the Top Shelf's 1.09), casts a shadow, brightens, and tilts a few degrees with
   a moving sheen (parallax). The tilt follows a pointer or touch surface if there is one, and
   otherwise leans toward where focus came from and settles, like a caption button tilting in the
   direction of the swipe. Its title moves down with it, so a lockup expands as one piece.
   Spacing leaves room for the lift.
6. **Reduce Motion.** With reduce motion (the OS setting, or the theme's motion "none"), there is
   no parallax, sheen, bump or animated transition. The focused item becomes a highlighted card
   (an accent ring and a lighter surface) at a fixed 1.04 scale, which shows focus without moving.
7. **Spatial navigation.** Arrow keys and remote direction keys move focus geometrically to the
   nearest item in that direction, preferring items that line up with the current one. Select
   (Enter, Space or the clickpad) activates. A shelf remembers its last focused card, so coming
   back to a row returns to where you were. At an edge, focus stays put and the item gives a small
   bump (no bump under reduce motion).
8. **Focus is never lost.** Focus starts on the first content item (not the tab bar), or on an
   item marked `autofocus`. If the focused item disappears or focus falls to the page, it returns
   to the last focused item or the first one. Focus never moves without input.
9. **Menu/Back.** Escape, Backspace and the TV Back keys act as Back. In an alert, Back cancels.
   In content, it returns focus to the selected tab of the tab bar. On the tab bar it does nothing
   in the app, so the platform's Back (exit to Home) still works.
10. **The tab bar.** `TVTabBar` sits at the top, inside the safe area: 68 units tall, its top 46
    from the screen's top. It is translucent with an opaque selected tab, and the selected tab
    gets a shadow when the bar has focus. Moving focus along the bar switches tabs. Down enters
    the content.
11. **Alerts.** `TVAlert` is a centred, modal card with a short title, an optional message and up
    to three stacked buttons: the default first, destructive next, Cancel last. Focus starts on
    the default button and stays inside until the alert closes. Back cancels it.
12. **Full screen.** On a TV, a workspace whose TV design is one `TVScreen` panel fills the screen
    with no app chrome (top bar, tabs or panel headers). The design system's own shortcuts (⌘K)
    still work.
13. **Original look.** Card art is the project's icons on theme-tone gradients. Nothing is copied
    from Apple: no SF Symbols, SF fonts, layered images or system artwork.

## Where it lives

- `web/src/ds/tvModel.ts`: the pure focus engine (geometry, focus memory, Back, focus effect),
  unit-tested in `web/src/ds/tv.test.ts`.
- `web/src/ds/tv.tsx` and `tv.css`: `TVScreen` (the engine's root), `TVTabBar`, `TVSection`,
  `TVShelf`, `TVCard`, `TVStatTile`, `TVChart`, `TVList`, `TVButtonRow`, `TVAlert` and `TVHero`.
- `web/src/render/catalogTv.ts`: the catalog group `tv`, with typed schemas. The server checks
  them (`internal/rux/next_validate_tv.go`), including that TV blocks appear only in a workspace's
  `adapt.tv` design.
