// The design system's components: thin, styled layers over React Aria Components. React Aria
// does the hard parts (press handling that works for touch, mouse, keyboard and screen readers;
// focus management; ARIA roles and labels); these add the look from the theme tokens.

import type { CSSProperties, ReactNode } from "react";
import {
  Button as AriaButton, type ButtonProps as AriaButtonProps,
  TextField as AriaTextField, Label, Input, TextArea as AriaTextArea, Text, FieldError,
  Switch as AriaSwitch, Slider as AriaSlider, SliderTrack, SliderThumb, SliderOutput,
  Select as AriaSelect, SelectValue, Popover, ListBox, ListBoxItem,
  Tabs as AriaTabs, TabList, Tab, TabPanel,
  GridList, GridListItem, TooltipTrigger, Tooltip, Meter as AriaMeter,
  MenuTrigger, Menu, MenuItem, Separator,
  type Key, type Selection,
} from "react-aria-components";
import { Icon } from "./icons";
import { Ticker } from "./motion";
import { formatShortcut, useShortcut } from "./sizeClass";

type Tone = "default" | "muted" | "accent" | "success" | "warning" | "danger" | "info";

/** A workspace's own parts of a row-drawing component: a per-row template and the row element's
 *  extra DOM props (its per-row events). Both optional: without them it draws as it always has. */
export type RowSlots<T> = { render?: (row: T, index: number, selected: boolean) => ReactNode; props?: (row: T, index: number) => Record<string, unknown> };
const gapOf = (g?: number) => (g === undefined ? undefined : `calc(var(--u) * ${g})`);

export function Stack({ gap = 3, padding, align, grow, scroll, children, style }: {
  gap?: number; padding?: number; align?: "start" | "center" | "end" | "stretch"; grow?: boolean; scroll?: boolean; children?: ReactNode; style?: CSSProperties;
}) {
  return (
    <div className={`ds-stack${grow ? " ds-fill" : ""}${scroll ? " ds-scroll" : ""}`}
      style={{ gap: gapOf(gap), padding: gapOf(padding), alignItems: align, ...style }}>{children}</div>
  );
}

export function Row({ gap = 2, justify, align = "center", wrap = true, grow, children, style }: {
  gap?: number; justify?: "start" | "center" | "end" | "between"; align?: "start" | "center" | "end" | "stretch"; wrap?: boolean; grow?: boolean; children?: ReactNode; style?: CSSProperties;
}) {
  return (
    <div className={`ds-row${grow ? " ds-fill" : ""}`} style={{
      gap: gapOf(gap), alignItems: align, flexWrap: wrap ? "wrap" : "nowrap",
      justifyContent: justify === "between" ? "space-between" : justify ? `flex-${justify}`.replace("flex-center", "center") : undefined, ...style,
    }}>{children}</div>
  );
}

export function Grid({ columns = 2, minWidth = 220, gap = 3, children }: { columns?: number; minWidth?: number; gap?: number; children?: ReactNode }) {
  return (
    <div className="ds-grid" style={{ gap: gapOf(gap), gridTemplateColumns: `repeat(auto-fit, minmax(min(${minWidth}px, 100%), 1fr))`, maxWidth: columns ? undefined : undefined }}>
      {children}
    </div>
  );
}

export function Heading({ level = 2, children, id }: { level?: 1 | 2 | 3 | 4; children?: ReactNode; id?: string }) {
  const Tag = `h${level}` as "h1";
  return <Tag className="ds-heading" data-level={level} id={id}>{children}</Tag>;
}

export function TextBlock({ tone = "default", size = "md", children, mono }: { tone?: Tone; size?: "sm" | "md" | "lg"; children?: ReactNode; mono?: boolean }) {
  return <p className={`ds-text${mono ? " mono" : ""}`} data-tone={tone} data-size={size}>{children}</p>;
}

export function Eyebrow({ children }: { children?: ReactNode }) { return <div className="ds-eyebrow">{children}</div>; }

export function Card({ variant = "raised", padding, children, title, labelledBy, header, actions, footer }: {
  variant?: "raised" | "flat" | "outline" | "accent"; padding?: number; children?: ReactNode; title?: string; labelledBy?: string;
  /** Optional parts: a header row (header, then actions at its end) above the content, a footer under it. */
  header?: ReactNode; actions?: ReactNode; footer?: ReactNode;
}) {
  const head = header !== undefined || actions !== undefined;
  return (
    <section className="ds-card" data-variant={variant} style={{ padding: gapOf(padding) }} aria-label={title && !labelledBy ? title : undefined} aria-labelledby={labelledBy}>
      {head && <div className="ds-card-head"><div className="ds-card-title">{header}</div>{actions !== undefined && <div className="ds-card-actions">{actions}</div>}</div>}
      {children}
      {footer !== undefined && <div className="ds-card-foot">{footer}</div>}
    </section>
  );
}

export function Divider() { return <hr className="ds-divider" />; }

/** The design library's variants: inverted = the text color as the fill (the void's primary);
 *  needs = an amber tint for anything waiting on the person. */
export type ButtonLibraryVariant = "inverted" | "needs";

export type ButtonProps = Omit<AriaButtonProps, "children" | "className"> & {
  /** HIG styles: primary = bordered prominent, default = bordered, tinted, ghost = borderless, danger = destructive bordered. */
  variant?: "default" | "primary" | "tinted" | "ghost" | "danger" | ButtonLibraryVariant; size?: "sm" | "md" | "lg"; icon?: string; children?: ReactNode; label?: string; tooltip?: string;
  /** rounded (default): the theme radius; pill: fully round ends; round: a circle (icon-only send,
   *  +, close); control: the theme's shape.controls (pill or rounded), for composers and options. */
  shape?: "rounded" | "pill" | "round" | "control";
  /** HIG roles: destructive tints the label red; cancel uses a regular weight. */
  role?: "destructive" | "cancel";
  /** A keyboard shortcut like "mod+s" (⌘ on Apple platforms, Ctrl elsewhere): pressing it presses the button. */
  shortcut?: string;
};

/** A button. Icon-only buttons need `label`, which becomes the accessible name and the tooltip. */
export function Button({ variant = "default", size = "md", shape, icon, children, label, tooltip, role, shortcut, ...rest }: ButtonProps) {
  const iconOnly = !children && !!icon;
  useShortcut(rest.isDisabled ? undefined : shortcut, rest.onPress ? () => (rest.onPress as () => void)() : undefined);
  const btn = (
    <AriaButton {...rest} className="ds-button" data-variant={variant} data-size={size} data-shape={shape} data-role={role} data-icon-only={iconOnly || undefined}
      aria-label={iconOnly ? label : rest["aria-label"]} aria-keyshortcuts={shortcut ? shortcutAria(shortcut) : undefined}>
      {icon && <Icon name={icon} />}{children}
    </AriaButton>
  );
  const baseTip = tooltip ?? (iconOnly ? label : undefined);
  const tip = baseTip && shortcut ? `${baseTip} (${formatShortcut(shortcut)})` : baseTip;
  if (!tip) return btn;
  return (
    <TooltipTrigger delay={500}>
      {btn}
      <Tooltip className="ds-tooltip" offset={6}>{tip}</Tooltip>
    </TooltipTrigger>
  );
}

/** aria-keyshortcuts wants "Meta+Shift+N" / "Control+Shift+N". */
export function shortcutAria(s: string): string {
  const mac = /Mac|iPhone|iPad/.test(typeof navigator === "undefined" ? "" : navigator.platform || navigator.userAgent);
  return s.split("+").map((p) => { const k = p.trim().toLowerCase(); return k === "mod" ? (mac ? "Meta" : "Control") : k === "shift" ? "Shift" : k === "alt" ? "Alt" : k.length === 1 ? k.toUpperCase() : k; }).join("+");
}

export function TextField({ label, value, onChange, placeholder, description, multiline, autoFocus, onSubmit, hideLabel, isRequired, errorMessage, secure }: {
  label: string; value: string; onChange: (v: string) => void; placeholder?: string; description?: string; multiline?: boolean;
  autoFocus?: boolean; onSubmit?: () => void; hideLabel?: boolean; isRequired?: boolean; errorMessage?: string; secure?: boolean;
}) {
  return (
    <AriaTextField className="ds-field" value={value} onChange={onChange} autoFocus={autoFocus} isRequired={isRequired} isInvalid={!!errorMessage}>
      <Label className={hideLabel ? "sr-only" : "ds-label"}>{label}</Label>
      {multiline
        ? <AriaTextArea className="ds-textarea" placeholder={placeholder} rows={2}
            onKeyDown={(e) => { if (onSubmit && e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); onSubmit(); } }} />
        : <Input className="ds-input" placeholder={placeholder} type={secure ? "password" : undefined} autoComplete={secure ? "current-password" : undefined}
            onKeyDown={(e) => { if (onSubmit && e.key === "Enter") { e.preventDefault(); onSubmit(); } }} />}
      {description && <Text slot="description" className="ds-help">{description}</Text>}
      <FieldError className="ds-error">{errorMessage}</FieldError>
    </AriaTextField>
  );
}

export function Switch({ label, isSelected, onChange }: { label: string; isSelected: boolean; onChange: (v: boolean) => void }) {
  return (
    <AriaSwitch className="ds-switch" isSelected={isSelected} onChange={onChange}>
      <span className="track" aria-hidden="true" />{label}
    </AriaSwitch>
  );
}

export function Slider({ label, value, onChange, min, max, step = 1, format }: {
  label: string; value: number; onChange: (v: number) => void; min: number; max: number; step?: number; format?: (v: number) => string;
}) {
  return (
    <AriaSlider className="ds-slider" value={value} onChange={(v) => onChange(v as number)} minValue={min} maxValue={max} step={step}>
      <Label className="ds-label">{label}</Label>
      <SliderOutput>{({ state }) => (format ? format(state.getThumbValue(0)) : state.getThumbValueLabel(0))}</SliderOutput>
      <SliderTrack className="track">
        {({ state }) => (<>
          <div className="fill" style={{ width: `${state.getThumbPercent(0) * 100}%` }} />
          <SliderThumb className="thumb" />
        </>)}
      </SliderTrack>
    </AriaSlider>
  );
}

export function Select<T extends string>({ label, value, onChange, options, hideLabel, option }: {
  label: string; value: T; onChange: (v: T) => void; options: { id: T; label: string; description?: string }[]; hideLabel?: boolean;
  /** Each option's content in the list and its events (the button shows the chosen one's label). */
  option?: RowSlots<{ id: T; label: string; description?: string }>;
}) {
  return (
    <AriaSelect className="ds-field" selectedKey={value} onSelectionChange={(k) => k != null && onChange(k as T)}>
      <Label className={hideLabel ? "sr-only" : "ds-label"}>{label}</Label>
      <AriaButton className="ds-button ds-select-button">
        {option?.render ? <SelectValue>{() => options.find((o) => o.id === value)?.label ?? ""}</SelectValue> : <SelectValue />}
        <Icon name="chevronDown" />
      </AriaButton>
      <Popover className="ds-popover" offset={4}>
        <ListBox className="ds-listbox">
          {options.map((o, i) => (
            <ListBoxItem key={o.id} id={o.id} className="ds-option" textValue={o.label} {...option?.props?.(o, i)}>
              {option?.render ? option.render(o, i, o.id === value) : (<>
                <span>{o.label}</span>
                {o.description && <span className="ds-help" style={{ marginLeft: "auto" }}>{o.description}</span>}
              </>)}
            </ListBoxItem>
          ))}
        </ListBox>
      </Popover>
    </AriaSelect>
  );
}

export function Tabs({ label, tabs, selected, onChange, tabProps, trailing }: {
  label: string; tabs: { id: string; label: ReactNode; content: ReactNode; name?: string }[]; selected?: string; onChange?: (id: string) => void;
  /** A tab element's extra props (its per-row events). */
  tabProps?: (index: number) => Record<string, unknown>;
  /** Drawn at the end of the tab list's row (a button, a count). */
  trailing?: ReactNode;
}) {
  const list = (
    <TabList className="ds-tablist" aria-label={label}>
      {tabs.map((t, i) => <Tab key={t.id} id={t.id} className="ds-tab" aria-label={t.name} {...tabProps?.(i)}>{t.label}</Tab>)}
    </TabList>
  );
  return (
    <AriaTabs className="ds-tabs" selectedKey={selected} onSelectionChange={(k: Key) => onChange?.(String(k))}>
      {trailing !== undefined ? <div className="ds-tabs-head">{list}<div className="ds-tabs-trailing">{trailing}</div></div> : list}
      {tabs.map((t) => <TabPanel key={t.id} id={t.id} className="ds-tabpanel">{t.content}</TabPanel>)}
    </AriaTabs>
  );
}

export type MenuEntry = { id: string; label: string; icon?: string; tone?: "default" | "danger"; separatorBefore?: boolean; shortcut?: string; isDisabled?: boolean };

/** The items of a menu, with separators, icons and shortcut hints. */
export function MenuItems({ label, items, onAction, item }: { label: string; items: MenuEntry[]; onAction: (id: string) => void; item?: RowSlots<MenuEntry> }) {
  return (
    <Menu className="ds-menu" aria-label={label} onAction={(k) => onAction(String(k))} disabledKeys={items.filter((i) => i.isDisabled).map((i) => i.id)}>
      {items.flatMap((it, i) => [
        ...(it.separatorBefore ? [<Separator key={`${it.id}-sep`} className="ds-menu-sep" />] : []),
        <MenuItem key={it.id} id={it.id} textValue={it.label} className="ds-option ds-menu-item" data-tone={it.tone === "danger" ? "danger" : undefined} {...item?.props?.(it, i)}>
          {item?.render ? item.render(it, i, false) : (<>
            {it.icon ? <Icon name={it.icon} /> : <span className="ds-menu-gutter" aria-hidden="true" />}<span>{it.label}</span>
            {it.shortcut && <kbd className="ds-menu-shortcut" aria-hidden="true">{formatShortcut(it.shortcut)}</kbd>}
          </>)}
        </MenuItem>,
      ])}
    </Menu>
  );
}

/** A button that opens a menu (React Aria: arrow keys, typeahead, Escape, focus return). With
 *  `title` it's a pull-down button (title and chevron); without, an icon button. */
export function MenuButton({ label, icon = "dots", items, onAction, size = "sm", title, variant, trigger, item }: {
  label: string; icon?: string; items: MenuEntry[]; onAction: (id: string) => void; size?: "sm" | "md" | "lg"; title?: string; variant?: ButtonProps["variant"];
  /** A workspace's own trigger content (inside a plain pressable named by label: put no buttons in it). */
  trigger?: ReactNode;
  /** Each menu item's content and its events. */
  item?: RowSlots<MenuEntry>;
}) {
  return (
    <MenuTrigger>
      {trigger !== undefined
        ? <AriaButton className="hig-slot-trigger" aria-label={label}>{trigger}</AriaButton>
        : title
        ? <Button variant={variant ?? "default"} size={size} aria-label={label === title ? undefined : label}>{title}<Icon name="chevronDown" className="ds-pulldown-chevron" /></Button>
        : <Button variant={variant ?? "ghost"} size={size} icon={icon} label={label} />}
      <Popover className="ds-popover ds-menu-popover" offset={4} placement="bottom end">
        <MenuItems label={label} items={items} onAction={onAction} item={item} />
      </Popover>
    </MenuTrigger>
  );
}

export function Badge({ tone = "default", dot, pulse, children }: { tone?: Tone; dot?: boolean; pulse?: boolean; children?: ReactNode }) {
  return <span className="ds-badge" data-tone={tone}>{dot && <span className="ds-dot" data-pulse={pulse || undefined} aria-hidden="true" />}{children}</span>;
}

export function Metric({ label, value, delta, tone, slots }: {
  label: string; value: ReactNode; delta?: string; tone?: Tone;
  /** A workspace's own parts: leading and accessory beside the number, title (the label's place),
   *  footer (the delta's place, and the trend's). */
  slots?: { leading?: ReactNode; title?: ReactNode; footer?: ReactNode; accessory?: ReactNode };
}) {
  const num = <span className="value">{typeof value === "number" ? <Ticker value={value} /> : value}</span>;
  return (
    <div className="ds-metric" role="group" aria-label={label}>
      {slots?.leading !== undefined || slots?.accessory !== undefined
        ? <div className="ds-metric-top">{slots.leading}{num}{slots.accessory !== undefined && <span className="ds-metric-accessory">{slots.accessory}</span>}</div>
        : num}
      {slots?.title !== undefined ? <span className="label">{slots.title}</span> : <span className="label">{label}</span>}
      {slots?.footer !== undefined ? <div className="ds-metric-foot">{slots.footer}</div> : delta && <span className="delta ds-text" data-tone={tone ?? "muted"}>{delta}</span>}
    </div>
  );
}

export function Meter({ label, value, max = 100, tone, showValue = true }: { label: string; value: number; max?: number; tone?: "default" | "warning" | "danger"; showValue?: boolean }) {
  return (
    <AriaMeter className="ds-meter ds-field" value={value} maxValue={max} data-tone={tone}>
      {({ percentage, valueText }) => (<>
        <Row justify="between"><Label className="ds-label">{label}</Label>{showValue && <span className="ds-help">{valueText}</span>}</Row>
        <div className="bar"><div style={{ width: `${percentage}%` }} /></div>
      </>)}
    </AriaMeter>
  );
}

export type ListEntry = { id: string; primary: ReactNode; secondary?: ReactNode; leading?: ReactNode; trailing?: ReactNode; textValue: string };

/** A keyboard- and screen-reader-navigable list (ARIA grid) with optional single selection. */
export function List({ label, items, selected, onSelect, onAction, empty }: {
  label: string; items: ListEntry[]; selected?: string | null; onSelect?: (id: string) => void; onAction?: (id: string) => void; empty?: ReactNode;
}) {
  return (
    <GridList className="ds-list" aria-label={label} items={items}
      selectionMode={onSelect ? "single" : "none"} selectionBehavior="replace" disallowEmptySelection={false}
      selectedKeys={selected ? [selected] : []}
      onSelectionChange={(keys: Selection) => { if (keys !== "all") { const k = [...keys][0]; if (k != null) onSelect?.(String(k)); } }}
      onAction={onAction ? (k) => onAction(String(k)) : undefined}
      renderEmptyState={() => <div className="ds-empty">{empty ?? "Nothing here yet"}</div>}>
      {(it) => (
        <GridListItem id={it.id} textValue={it.textValue} className="ds-list-item">
          {it.leading}
          <div style={{ minWidth: 0, flex: 1 }}>
            <div className="primary">{it.primary}</div>
            {it.secondary && <div className="secondary">{it.secondary}</div>}
          </div>
          {it.trailing}
        </GridListItem>
      )}
    </GridList>
  );
}

export function Spinner({ label = "Loading" }: { label?: string }) {
  return <span className="ds-spinner" role="status" aria-label={label} />;
}

export function Kbd({ children }: { children: ReactNode }) { return <kbd className="ds-kbd">{children}</kbd>; }

export function Empty({ children }: { children: ReactNode }) { return <div className="ds-empty">{children}</div>; }

export function CodeBlock({ children, label }: { children: ReactNode; label?: string }) {
  return <pre className="ds-code" tabIndex={0} aria-label={label}>{children}</pre>;
}
