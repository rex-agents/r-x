// Build-time entry: the guide rux workspace --catalog prints and the block names the server
// checks an agent's workspace against, plus the theme presets (name -> theme spec) for clients
// that can't import the app (rux tui-next). Written next to the built app as guide.json.
import { systemPrompt } from "../src/shell/compose";
import { BLOCKS, blockSchemas } from "../src/render/catalog";
import { ICON_NAMES } from "../src/ds/icons";
import { THEME_PRESETS } from "../src/ds/theme";

export const guide = { guide: systemPrompt(), blocks: Object.keys(BLOCKS), icons: [...ICON_NAMES], schemas: blockSchemas(), presets: THEME_PRESETS };
