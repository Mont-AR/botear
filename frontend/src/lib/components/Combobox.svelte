<script lang="ts" generics="T extends string">
  // Lista desplegable en la que se puede escribir para buscar. Reemplaza a <select>.
  // Las acciones (por ejemplo, "+ Create new message") quedan fijas abajo: no se filtran ni
  // cuentan en maxVisible, y elegirlas no cambia el valor, solo avisa con onchange.
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import { tick } from 'svelte';
  import { filterOptions, moveIndex, type ComboOption } from '../combobox';

  let {
    value = $bindable(),
    options,
    actions = [],
    placeholder = 'Choose…',
    disabled = false,
    ariaLabel,
    maxVisible = 8,
    onchange,
  }: {
    value?: T;
    options: ComboOption<T>[];
    actions?: ComboOption[];
    placeholder?: string;
    disabled?: boolean;
    ariaLabel?: string;
    /** Cuántas opciones se ven a la vez; el resto, desplazando la lista o buscando. */
    maxVisible?: number;
    onchange?: (value: string) => void;
  } = $props();

  const uid = `combo-${Math.random().toString(36).slice(2, 9)}`;
  const ROW_REM = 2;

  let input: HTMLInputElement;
  let list = $state<HTMLSpanElement>();
  let open = $state(false);
  let query = $state('');
  let active = $state(-1);
  let place = $state({ top: 0, left: 0, width: 0, up: false });

  const selected = $derived(options.find((item) => item.value === value));
  const found = $derived(filterOptions(options, query));
  const items = $derived([...found, ...actions]);

  function position() {
    const rect = input.getBoundingClientRect();
    const rowPx = parseFloat(getComputedStyle(document.documentElement).fontSize) * ROW_REM;
    const height = (Math.min(found.length || 1, maxVisible) + actions.length) * rowPx + 16;
    const up = rect.bottom + height > window.innerHeight && rect.top > height;
    place = { top: up ? rect.top - 4 : rect.bottom + 4, left: rect.left, width: rect.width, up };
  }

  async function show() {
    if (disabled || open) return;
    open = true;
    query = '';
    active = Math.max(0, options.findIndex((item) => item.value === value));
    if (options.length === 0) active = actions.length > 0 ? 0 : -1;
    position();
    await tick();
    reveal();
  }

  function hide() {
    open = false;
    query = '';
    active = -1;
  }

  function choose(item: ComboOption, isAction: boolean) {
    if (!isAction) value = item.value as T;
    hide();
    onchange?.(item.value);
  }

  function reveal() {
    list?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.scrollIntoView({ block: 'nearest' });
  }

  async function onkeydown(event: KeyboardEvent) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (!open) return show();
      active = moveIndex(active, event.key === 'ArrowDown' ? 1 : -1, items.length);
      await tick();
      reveal();
    } else if (event.key === 'Enter') {
      event.preventDefault();
      if (!open) return show();
      if (active >= 0 && active < items.length) choose(items[active], active >= found.length);
    } else if (event.key === 'Escape') {
      if (open) {
        event.preventDefault();
        event.stopPropagation();
        hide();
      }
    } else if (event.key === 'Tab') {
      hide();
    }
  }

  function oninput(event: Event) {
    if (!open) {
      open = true;
      position();
    }
    query = (event.currentTarget as HTMLInputElement).value;
    active = items.length > 0 ? 0 : -1;
  }
</script>

<svelte:window
  onresize={() => open && position()}
  onscrollcapture={(event) => {
    if (open && !list?.contains(event.target as Node)) position();
  }}
/>

<span class="combo" class:open>
  <input
    bind:this={input}
    type="text"
    role="combobox"
    autocomplete="off"
    spellcheck="false"
    aria-label={ariaLabel}
    aria-expanded={open}
    aria-controls={`${uid}-list`}
    aria-autocomplete="list"
    aria-activedescendant={open && active >= 0 ? `${uid}-${active}` : undefined}
    value={open ? query : (selected?.label ?? '')}
    placeholder={open ? (selected?.label ?? placeholder) : placeholder}
    title={selected?.label}
    {disabled}
    onclick={show}
    {oninput}
    {onkeydown}
    onblur={hide}
  />
  <ChevronDown class="chevron" size={16} aria-hidden="true" />
  {#if open}
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <span
      bind:this={list}
      tabindex="-1"
      id={`${uid}-list`}
      role="listbox"
      class="popup"
      class:up={place.up}
      style:top={`${place.top}px`}
      style:left={`${place.left}px`}
      style:width={`${Math.max(place.width, 192)}px`}
      onmousedown={(event) => event.preventDefault()}
      onclick={(event) => event.preventDefault()}
    >
      <span class="found" style:max-height={`${maxVisible * ROW_REM}rem`}>
        {#each found as item, index (item.value)}
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <span
            id={`${uid}-${index}`}
            role="option"
            tabindex="-1"
            data-index={index}
            aria-selected={item.value === value}
            class="item"
            class:active={index === active}
            title={item.label}
            onclick={() => choose(item, false)}
            onmousemove={() => (active = index)}
          >
            {item.label}
          </span>
        {:else}
          <span class="item none">No matches</span>
        {/each}
      </span>
      {#if actions.length > 0}
        <span class="actions">
          {#each actions as item, offset (item.value)}
            {@const index = found.length + offset}
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <span
              id={`${uid}-${index}`}
              role="option"
              tabindex="-1"
              data-index={index}
              aria-selected="false"
              class="item"
              class:active={index === active}
              title={item.label}
              onclick={() => choose(item, true)}
              onmousemove={() => (active = index)}
            >
              {item.label}
            </span>
          {/each}
        </span>
      {/if}
    </span>
  {/if}
</span>

<style>
  .combo { display: block; position: relative; width: 100%; min-width: 0; }
  input { padding-right: 2rem; text-overflow: ellipsis; cursor: pointer; }
  .open input { cursor: text; }
  .combo :global(.chevron) { position: absolute; right: 0.55rem; top: 50%; transform: translateY(-50%); color: var(--text-2); pointer-events: none; }
  .popup {
    display: block;
    position: fixed;
    z-index: 1000;
    margin: 0;
    padding: 0.25rem;
    list-style: none;
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: 8px;
    box-shadow: var(--shadow);
    font-size: 0.88rem;
    font-weight: 400;
  }
  .popup.up { transform: translateY(-100%); }
  .found { display: block; overflow-y: auto; }
  .actions { display: block; border-top: 1px solid var(--line); margin-top: 0.25rem; padding-top: 0.25rem; }
  .item {
    display: block;
    height: 2rem;
    line-height: 2rem;
    padding: 0 0.6rem;
    border-radius: 6px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
    color: var(--text);
  }
  .item.active { background: var(--surface-2); }
  .item[aria-selected='true'] { font-weight: 600; color: var(--accent); }
  .item.none { color: var(--text-2); cursor: default; }
</style>
