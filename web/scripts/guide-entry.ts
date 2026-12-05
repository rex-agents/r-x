// Build-time entry: the guide rux workspace --catalog prints and the block names the server
// checks an agent's workspace against, plus the theme presets (name -> theme spec) for clients
// that can't import the app (rux, the terminal UI), and the data catalog (src/data/catalog.ts: the reads
// sources may use and the writes the api action may call), and the presets the old fixed blocks
// became (src/data/presets.ts). Written next to the built app as guide.json.
import { systemPrompt } from "../src/shell/compose";
import { BLOCKS, blockSchemas, blockSlots, TEMPLATE_SLOTS } from "../src/render/catalog";
import { GESTURE_NAMES } from "../src/render/gestureNames";
import { ICON_NAMES } from "../src/ds/icons";
import { THEME_PRESETS } from "../src/ds/theme";
import { dataManifest } from "../src/data/catalog";
import { LEGACY } from "../src/data/presets";

export const guide = { guide: systemPrompt(), blocks: Object.keys(BLOCKS), icons: [...ICON_NAMES], schemas: blockSchemas(), slots: blockSlots(), templateSlots: [...TEMPLATE_SLOTS], gestures: GESTURE_NAMES, presets: THEME_PRESETS, data: dataManifest(), legacy: LEGACY };
