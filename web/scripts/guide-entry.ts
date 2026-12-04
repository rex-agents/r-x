// Build-time entry: the guide rux workspace --catalog prints and the block names the server
// checks an agent's workspace against. Written next to the built app as guide.json.
import { systemPrompt } from "../src/shell/compose";
import { BLOCKS, blockSchemas } from "../src/render/catalog";
import { ICON_NAMES } from "../src/ds/icons";

export const guide = { guide: systemPrompt(), blocks: Object.keys(BLOCKS), icons: [...ICON_NAMES], schemas: blockSchemas() };
