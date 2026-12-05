<!--
  Beds: build plates of parts from approved requests. Staff pick the parts,
  slice them in PrusaSlicer with the settings each part shows, upload the
  G-code, and send the bed to a printer from here.
-->
<script lang="ts">
  import {
    Alert,
    AlertDescription,
    Badge,
    Button,
    Card,
    CardContent,
    CardDescription,
    CardHeader,
    CardTitle,
    Checkbox,
    ConfirmDialog,
    EmptyState,
    RadioGroupItem,
    RadioGroup,
    DialogTitle,
    DialogHeader,
    DialogFooter,
    DialogDescription,
    DialogContent,
    Dialog,
    Input,
    Label,
    Progress,
    Switch,
    toast,
  } from '@prusa/connect-ui/primitives';
  import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
  import ChevronUpIcon from '@lucide/svelte/icons/chevron-up';
  import SendIcon from '@lucide/svelte/icons/send';
  import FileBoxIcon from '@lucide/svelte/icons/file-box';
  import LayersIcon from '@lucide/svelte/icons/layers';
  import PlateIcon from '@lucide/svelte/icons/grid-2x2';
  import PlusIcon from '@lucide/svelte/icons/plus';
  import CircleAlertIcon from '@lucide/svelte/icons/circle-alert';
  import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';
  import UploadIcon from '@lucide/svelte/icons/upload';
  import XIcon from '@lucide/svelte/icons/x';
  import { onDestroy, onMount } from 'svelte';

  import ChoiceSelect from '../components/choice-select.svelte';
  import BedMap, { type MapObject } from '../components/bed-map.svelte';
  import MaterialPill from '../components/material-pill.svelte';
  import PartName from '../components/part-name.svelte';
  import TextInput from '../components/text-input.svelte';
  import { problemOf } from '../lib/api';
  import { JOB_PROGRESS_PATH, STATE_PATH, numberAt, textAt, type Device } from '@prusa/connect-ui/domain';
  import { heldApi, heldHost } from '../lib/host';
  import BedReview from './bed-review.svelte';
  import {
    ANY_MATERIAL,
    formatDuration,
    formatSize,
    formatWhen,
    partLabel,
    printerFit,
    stalePart,
    settingsLine,
    type Bed,
    type Candidate,
    type Choice,
  } from '../lib/types';

  let {
    building = $bindable(false),
  }: {
    /** True while the New bed form is open, in place of the board. */
    building?: boolean;
  } = $props();

  // Whether printing beds show their printer's camera; the switch is on the
  // Printing column.
  let showCameras = $state(true);

  const api = heldApi();
  const host = heldHost();

  // The printers, for sending a prepared bed and following a printing one.
  // Nothing starts by itself: staff send each bed.
  let cameras = $state(new Map<string, { name: string; stream: boolean; snapshot: boolean }>());
  let tick = $state(0);
  let sendingFrom = $state<string | undefined>(undefined); // the bed whose printer list is open

  const devices = $derived(
    [...host.fleet.devices].filter((d) => !d.retired).sort((a, b) => (a.name ?? a.id).localeCompare(b.name ?? b.id)),
  );
  const stateOf = (device: Device) => (device.connected ? (textAt(device, STATE_PATH) ?? 'UNKNOWN') : 'OFFLINE');
  const free = (device: Device) => device.connected && ['IDLE', 'READY', 'FINISHED', 'STOPPED'].includes(stateOf(device));
  const busyWith = (device: Device) =>
    beds.find((b) => b.device === device.id && (b.status === 'sending' || b.status === 'printing' || b.status === 'finished'));
  const offered = (bed: Bed) =>
    [...devices].sort(
      (a, b) =>
        Number(free(b)) - Number(free(a)) ||
        Number(printerFit(bed.model, b.model) === 'match') - Number(printerFit(bed.model, a.model) === 'match'),
    );
  const deviceOf = (id?: string) => devices.find((d) => d.id === id);
  const cameraSrc = (device: Device | undefined, t: number) => {
    const camera = device && cameras.get(device.id);
    if (!camera) return '';
    return camera.stream ? api.cameraUrl(camera.name, 'stream') : `${api.cameraUrl(camera.name, 'snapshot')}?t=${t}`;
  };
  const STATE_TONE: Record<string, 'success' | 'warning' | 'info' | 'destructive' | 'secondary'> = {
    PRINTING: 'info', IDLE: 'success', READY: 'success', FINISHED: 'warning', PAUSED: 'warning', ATTENTION: 'destructive',
    ERROR: 'destructive', OFFLINE: 'secondary', STOPPED: 'warning', BUSY: 'info',
  };

  // Taking a part off a print, maybe skipping it on the printer too.
  let dropping = $state<{ bed: Bed; part: Bed['parts'][number] } | undefined>(undefined);
  let dropOutcome = $state<string>('again');
  let dropCancel = $state(false);
  const CANCEL_VERB = 'core.command.cancel_object';
  const cancelBlocker = (bed: Bed, part: Bed['parts'][number]): string => {
    const device = deviceOf(bed.device);
    if (part.object_id === undefined) return 'The G-code does not name this part, so the printer cannot be told which object to skip.';
    if (!device?.connected) return 'The printer is not connected.';
    if (!(device.capabilities ?? []).includes(CANCEL_VERB)) return 'This printer cannot skip one object of a print.';
    return '';
  };
  const openDrop = (bed: Bed, part: Bed['parts'][number]) => {
    dropping = { bed, part };
    dropOutcome = 'again';
    dropCancel = cancelBlocker(bed, part) === '';
  };
  // The object under the pointer on a bed's map, or the part under it in a
  // list: both light up together.
  let hovered = $state<{ bed: string; object: number } | undefined>(undefined);
  const hoverPart = (bed: Bed, part: Bed['parts'][number], on: boolean) => {
    if (part.object_id === undefined) return;
    hovered = on ? { bed: bed.id, object: part.object_id } : undefined;
  };
  const litIn = (bed: Bed) => (hovered?.bed === bed.id ? hovered.object : undefined);

  // The objects of a bed's G-code as its map draws them: what each one is,
  // its material's colour, and whether the printer skipped it.
  const mapOf = (bed: Bed): MapObject[] =>
    (bed.gcode?.objects ?? []).map((o) => {
      const part = bed.parts.find((p) => p.object_id === o.id);
      const reported = bed.objects?.find((r) => r.id === o.id);
      const material = part?.material || part?.choices[0] || bed.material;
      return {
        id: o.id,
        name: o.name,
        polygon: o.polygon,
        label: part ? `${part.label} ${partLabel(part)}` : o.name,
        colour: material ? byName.get(material)?.color : undefined,
        cancelled: !!reported?.cancelled || !!part?.cancelled,
        off: part?.result === 'dropped' || part?.result === 'again',
      };
    });
  // The plate of each bed, shown on request: it takes room a column needs.
  let plateOpen = $state<Record<string, boolean>>({});
  const hasMap = (bed: Bed) => (bed.gcode?.objects ?? []).some((o) => (o.polygon?.length ?? 0) >= 3);
  const pickObject = (bed: Bed, id: number) => {
    const part = bed.parts.find((p) => p.object_id === id);
    if (part && (bed.status === 'printing' || bed.status === 'sending') && part.result !== 'dropped' && part.result !== 'again') {
      openDrop(bed, part);
    }
  };

  const confirmDrop = async () => {
    const target = dropping;
    if (!target) return;
    await act(() =>
      api.dropPart(target.bed.id, target.part.request_id, target.part.part_id, dropOutcome === 'again' ? 'again' : 'dropped', dropCancel),
    );
    if (!problem) dropping = undefined;
  };

  const send = (bed: Bed, device: Device) => {
    const fit = printerFit(bed.model, device.model);
    const warnings = (bed.checks ?? []).filter((c) => c.level === 'warning');
    confirm = {
      title: `Start ${bed.name} on ${device.name ?? device.id}?`,
      text:
        (fit === 'other' ? `It was sliced for ${bed.model}, and this printer is ${device.model}. ` : '') +
        (warnings.length ? `Check before printing: ${warnings.map((c) => c.text).join(' ')} ` : '') +
        `Make sure the plate is clear and ${bed.material || 'the right material'} is loaded.`,
      label: 'Start',
      destructive: fit === 'other' || warnings.length > 0,
      run: async () => {
        // The person read the model warning above; the server checks again.
        await api.startBed(bed.id, device.id, fit === 'other');
        sendingFrom = undefined;
      },
    };
  };

  let beds = $state<Bed[]>([]);
  let materials = $state<Choice[]>([]);
  let problem = $state('');
  let busy = $state(false);
  let progress = $state<Record<string, number>>({});
  let uploading = $state<Record<string, string>>({}); // the file each bed is uploading
  let timer: ReturnType<typeof setInterval> | undefined;
  let confirm = $state<{ title: string; text: string; label: string; destructive?: boolean; run: () => Promise<unknown> } | undefined>(undefined);

  // The bed being built or changed.
  let editId = $state('');
  let name = $state('');
  let material = $state('');
  let note = $state('');
  let candidates = $state<Candidate[]>([]);
  let chosen = $state<Record<string, boolean>>({});

  const key = (requestId: string, partId: string) => `${requestId}/${partId}`;
  const byName = $derived(new Map(materials.map((c) => [c.name, c])));

  const groups = $derived.by(() => {
    const byRequest = new Map<string, { label: string; title: string; requester: string; needed?: string; notes?: string; rows: Candidate[] }>();
    for (const c of candidates) {
      const group = byRequest.get(c.request_id) ?? { label: c.label, title: c.title, requester: c.requester, needed: c.needed_by, notes: c.options.notes, rows: [] };
      group.rows.push(c);
      byRequest.set(c.request_id, group);
    }
    return [...byRequest.entries()];
  });

  const picked = $derived(Object.values(chosen).filter(Boolean).length);

  // Parts on one bed print with one profile; mixed settings are worth a look.
  const mixed = $derived.by(() => {
    const lines = new Set(
      candidates.filter((c) => chosen[key(c.request_id, c.part.id)] && c.settings).map((c) => settingsLine({ ...c.settings!, copies: 1 })),
    );
    return lines.size > 1;
  });

  // Every approved part no bed holds yet, for the "Waiting for a bed" list.
  let waiting = $state<Candidate[]>([]);

  // The materials the waiting parts ask for, first choices and backups, with
  // how many parts take each; no preference is left out. A bed being changed
  // keeps its own material in the list.
  const relevant = $derived.by(() => {
    const count = new Map<string, number>();
    for (const c of waiting) {
      for (const choice of new Set(c.choices)) {
        if (choice && choice !== ANY_MATERIAL) count.set(choice, (count.get(choice) ?? 0) + 1);
      }
    }
    if (material && !count.has(material)) count.set(material, 0);
    return [...count.entries()]
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .map(([name, n]) => {
        const type = byName.get(name)?.type;
        return { value: name, label: `${name}${type ? ` · ${type}` : ''} (${n} part${n === 1 ? '' : 's'})` };
      });
  });
  const WAITING_SHOWN = 6;
  let waitingAll = $state(false);

  const waitingGroups = $derived.by(() => {
    const byRequest = new Map<string, { label: string; title: string; requester: string; needed?: string; rows: Candidate[] }>();
    for (const c of waiting) {
      const group = byRequest.get(c.request_id) ?? { label: c.label, title: c.title, requester: c.requester, needed: c.needed_by, rows: [] };
      group.rows.push(c);
      byRequest.set(c.request_id, group);
    }
    // Earliest deadline first, then the order the server answered.
    return [...byRequest.entries()].sort(([, a], [, b]) => (a.needed ?? '9999').localeCompare(b.needed ?? '9999'));
  });

  const active = $derived(beds.some((b) => b.status === 'sending' || b.status === 'printing'));

  const load = async () => {
    try {
      const [answer, open] = await Promise.all([api.beds(), api.candidates('')]);
      beds = answer.beds;
      waiting = open.candidates;
      problem = '';
    } catch (error) {
      problem = problemOf(error);
    }
  };

  const loadCandidates = async () => {
    try {
      const fresh = (await api.candidates(material)).candidates;
      // Parts already on the bed being changed stay offered.
      const keep = candidates.filter((c) => chosen[key(c.request_id, c.part.id)] && !fresh.some((f) => f.part.id === c.part.id));
      candidates = [...keep, ...fresh];
    } catch (error) {
      problem = problemOf(error);
    }
  };

  let ticker: ReturnType<typeof setInterval> | undefined;
  let refreshed = 0;

  onMount(async () => {
    void load();
    void api.cameras().then((found) => (cameras = found)).catch(() => undefined);
    try {
      materials = (await api.materials()).catalog.choices;
    } catch {
      materials = [];
    }
    // Every few seconds while a bed prints, every 15 s otherwise.
    timer = setInterval(() => {
      refreshed += 5;
      if (document.hidden || building) return;
      if (active || refreshed >= 15) {
        refreshed = 0;
        void load();
      }
    }, 5000);
    ticker = setInterval(() => (tick += 1), 4000);
  });
  onDestroy(() => {
    clearInterval(timer);
    clearInterval(ticker);
  });

  const startNew = (preset: Candidate[] = []) => {
    building = true;
    editId = '';
    name = '';
    note = '';
    material = '';
    chosen = Object.fromEntries(preset.map((c) => [key(c.request_id, c.part.id), true]));
    candidates = [];
    void loadCandidates();
  };

  /** Opens the New bed form, for the page's New bed button. */
  export const newBed = () => startNew();

  const startEdit = (bed: Bed) => {
    building = true;
    editId = bed.id;
    name = bed.name;
    material = bed.material ?? '';
    note = bed.note ?? '';
    chosen = Object.fromEntries(bed.parts.map((p) => [key(p.request_id, p.part_id), true]));
    // The bed's own parts, shaped as candidates so the list shows them.
    candidates = bed.parts.map((p) => ({
      request_id: p.request_id, label: p.label, title: p.title, requester: p.requester, needed_by: p.needed_by,
      part: { id: p.part_id, name: p.name, copy: p.copy, status: 'planned', prints: 0 }, choices: [], first: true,
      options: { materials: [], notes: p.notes }, settings: p.settings,
    }));
    void loadCandidates();
  };

  const save = async () => {
    busy = true;
    problem = '';
    try {
      const parts = Object.entries(chosen)
        .filter(([, on]) => on)
        .map(([k]) => {
          const [request_id = '', part_id = ''] = k.split('/');
          return { request_id, part_id };
        });
      await api.saveBed(editId, { name, material, note, parts });
      building = false;
      await load();
    } catch (error) {
      problem = problemOf(error);
    } finally {
      busy = false;
    }
  };

  const sendFile = (bed: Bed, file: File, kind: 'gcode' | 'project') => {
    uploading = { ...uploading, [bed.id]: file.name };
    const onProgress = (sent: number, total: number) => (progress = { ...progress, [bed.id]: total ? sent / total : 0 });
    return kind === 'gcode' ? api.uploadGcode(bed.id, file, onProgress) : api.uploadProject(bed.id, file, onProgress);
  };

  // The bed's PrusaSlicer project: written by the server with every part laid
  // out, or the one staff saved and uploaded. Opening it downloads the .3mf.
  const openProject = async (bed: Bed, fresh = false) => {
    busy = true;
    problem = '';
    try {
      const { url, project } = await api.bedProject(bed.id, fresh);
      // Review note: url is a one-time download link the module's server made,
      // built from the operator's portal_url, which module.yaml declares under
      // egress (from: ui). Staff open it in a new tab to download the .3mf.
      window.open(url, '_blank', 'noopener');
      if (project.skipped?.length) toast.warning(`${project.skipped.length} part(s) left out of the project. Add them in PrusaSlicer.`);
      await load();
    } catch (error) {
      problem = problemOf(error);
    } finally {
      busy = false;
    }
  };

  const downloadProject = async (bed: Bed) => {
    try {
      // Review note: a one-time download link on the operator's portal_url,
      // declared under egress in module.yaml (from: ui).
      window.open((await api.projectLink(bed.id)).url, '_blank', 'noopener');
    } catch (error) {
      problem = problemOf(error);
    }
  };

  // G-code and the saved project, one of each, picked or dropped together.
  // Every name that does not name this bed is confirmed once, the project
  // goes first, and one message sums up both uploads and their checks.
  const uploadSet = async (bed: Bed, files: File[]) => {
    const gcodes = files.filter((f) => GCODE.test(f.name));
    const projects = files.filter((f) => /\.3mf$/i.test(f.name));
    const others = files.filter((f) => !GCODE.test(f.name) && !/\.3mf$/i.test(f.name));

    if (others.length) {
      toast.error(`${others.map((f) => f.name).join(', ')}: neither G-code nor a .3mf project.`);
      return;
    }

    if (gcodes.length > 1 || projects.length > 1) {
      toast.error('Upload one G-code and one project at most.');
      return;
    }

    const set = [...projects.map((f) => ({ file: f, kind: 'project' as const })), ...gcodes.map((f) => ({ file: f, kind: 'gcode' as const }))];
    if (!set.length) return;

    const run = async () => {
      busy = true;
      problem = '';
      try {
        for (const { file, kind } of set) await sendFile(bed, file, kind);
        const saved = (await api.beds()).beds.find((b) => b.id === bed.id);
        const warnings = (saved?.checks ?? []).filter((c) => c.level === 'warning');
        const unmatched = gcodes.length ? (saved?.parts ?? []).filter((p) => !p.object && !p.result) : [];
        const what = set.map((s) => (s.kind === 'gcode' ? 'G-code' : 'project')).join(' and ');
        if (unmatched.length) {
          toast.warning(
            `${what} of ${bed.name} saved. ${unmatched.length} part${unmatched.length === 1 ? '' : 's'} match no object: ${unmatched.map((p) => `${p.label} ${partLabel(p)}`).join(', ')}`,
          );
        } else if (warnings.length) {
          toast.warning(`${what} of ${bed.name} saved, with ${warnings.length} thing${warnings.length === 1 ? '' : 's'} to check before printing.`);
        } else {
          toast.success(`${what} of ${bed.name} saved.`);
        }
        await load();
      } catch (error) {
        problem = problemOf(error);
      } finally {
        busy = false;
        const { [bed.id]: _, ...rest } = progress;
        progress = rest;
        const { [bed.id]: __, ...left } = uploading;
        uploading = left;
      }
    };

    const strangers = set.filter(({ file }) => !file.name.startsWith(`bed-${bed.id}`));
    if (!strangers.length) {
      void run();
      return;
    }

    const lines = strangers.map(({ file }) => {
      const named = /^bed-([A-Za-z0-9_-]+?)(?=[ _.-]|$)/.exec(file.name)?.[1];
      return named ? `${file.name} looks like the file of another bed (bed-${named}).` : `${file.name} does not name a bed.`;
    });
    confirm = {
      title: `Upload ${strangers.length === 1 ? 'this file' : 'these files'} to ${bed.name}?`,
      text: `${lines.join(' ')} This bed is bed-${bed.id}.`,
      label: 'Upload anyway',
      run,
    };
  };

  const pickedFiles = (bed: Bed, input: HTMLInputElement) => {
    const files = [...(input.files ?? [])];
    input.value = '';
    if (files.length) void uploadSet(bed, files);
  };

  // A file dropped on a bed card: G-code or a saved project, checked against
  // the bed's name first.
  let dragOver = $state<string | undefined>(undefined);
  const GCODE = /\.(bgcode|gcode|gco|g)$/i;
  const accepts = (bed: Bed) => bed.status === 'draft' || bed.status === 'prepared';

  const dropped = (bed: Bed, event: DragEvent) => {
    event.preventDefault();
    dragOver = undefined;
    const files = [...(event.dataTransfer?.files ?? [])];
    if (!files.length || !accepts(bed)) return;
    void uploadSet(bed, files);
  };

  const act = async (work: () => Promise<unknown>) => {
    busy = true;
    problem = '';
    try {
      await work();
      await load();
    } catch (error) {
      problem = problemOf(error);
    } finally {
      busy = false;
    }
  };

  const STATUS_TONE: Record<string, 'default' | 'info' | 'warning' | 'success' | 'secondary'> = {
    draft: 'secondary', prepared: 'info', sending: 'warning', printing: 'warning', finished: 'success', reviewed: 'secondary',
  };
  const STATUS_TEXT: Record<string, string> = {
    draft: 'To be sliced', prepared: 'Ready to print', sending: 'Sending', printing: 'Printing', finished: 'To review', reviewed: 'Done',
  };
  // Along the timeline: to be sliced, ready, printing, to review, done; the
  // oldest first within each.
  const order = ['draft', 'prepared', 'sending', 'printing', 'finished', 'reviewed'];
  const stageOf = (b: Bed) => (b.status === 'prepared' && !b.gcode ? 'draft' : b.status);
  const sorted = $derived(
    [...beds].sort((a, b) => order.indexOf(stageOf(a)) - order.indexOf(stageOf(b)) || a.created_at.localeCompare(b.created_at)),
  );
  const stageText = (b: Bed) => STATUS_TEXT[stageOf(b)] ?? b.status;

  // What to slice: the bed's parts grouped by what they ask for, and what
  // does not agree across the bed.
  let sliceOpen = $state<Record<string, boolean>>({});
  const isSliceOpen = (bed: Bed) => sliceOpen[bed.id] ?? (bed.status === 'draft' || !bed.gcode);
  const sliceGroups = (bed: Bed) => {
    const groups = new Map<string, { choices: string[]; settings?: Bed['parts'][number]['settings']; parts: Bed['parts'] }>();
    for (const p of bed.parts) {
      const k = [p.choices.join('|'), p.settings?.layer_height, p.settings?.infill, p.settings?.supports].join('/');
      const group = groups.get(k) ?? { choices: p.choices, settings: p.settings, parts: [] };
      group.parts.push(p);
      groups.set(k, group);
    }
    return [...groups.values()];
  };
  const conflicts = (bed: Bed): string[] => {
    const out: string[] = [];
    const layers = [...new Set(bed.parts.map((p) => p.settings?.layer_height).filter(Boolean))];
    if (layers.length > 1) out.push(`Different layer heights: ${layers.join(', ')} mm`);
    const types = [...new Set(bed.parts.map((p) => byName.get(p.choices[0] ?? '')?.type).filter(Boolean))];
    if (types.length > 1) out.push(`Different material types: ${types.join(', ')}`);
    const firsts = [...new Set(bed.parts.map((p) => p.choices[0]).filter((c) => c && c !== ANY_MATERIAL))];
    if (types.length <= 1 && firsts.length > 1) out.push(`Different first-choice materials: ${firsts.join(', ')}`);
    const supports = new Set(bed.parts.map((p) => p.settings?.supports ?? 'none'));
    if (supports.size > 1 && supports.has('none')) out.push('Supports on some parts only');
    return out;
  };

  // The beds by stage, one column each. Done beds show only when asked.
  type BedFilter = 'ready' | 'gcode' | 'printing' | 'review' | 'done' | 'all';
  const BED_FILTERS: { id: BedFilter; label: string; test: (b: Bed) => boolean }[] = [
    { id: 'all', label: 'All', test: (b) => b.status !== 'archived' },
    { id: 'gcode', label: 'To be sliced', test: (b) => b.status === 'draft' || (b.status === 'prepared' && !b.gcode) },
    { id: 'ready', label: 'Ready to print', test: (b) => b.status === 'prepared' && !!b.gcode },
    { id: 'printing', label: 'Printing', test: (b) => b.status === 'sending' || b.status === 'printing' },
    { id: 'review', label: 'To review', test: (b) => b.status === 'finished' },
    { id: 'done', label: 'Done', test: (b) => b.status === 'reviewed' },
  ];
  let showDone = $state(false);
  const COLUMNS: { id: BedFilter; label: string }[] = [
    { id: 'gcode', label: 'To be sliced' },
    { id: 'ready', label: 'Ready to print' },
    { id: 'printing', label: 'Printing' },
    { id: 'review', label: 'To review' },
    { id: 'done', label: 'Done' },
  ];
  const bedsIn = (id: BedFilter) => sorted.filter(BED_FILTERS.find((f) => f.id === id)!.test);
</script>

{#snippet bedCard(bed: Bed, compact: boolean)}
      <li
        class={['relative rounded-card', dragOver === bed.id && 'ring-2 ring-primary ring-offset-2 ring-offset-background']}
        ondragover={(e) => {
          if (!accepts(bed)) return;
          e.preventDefault();
          dragOver = bed.id;
        }}
        ondragleave={(e) => {
          if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node | null)) dragOver = undefined;
        }}
        ondrop={(e) => dropped(bed, e)}
      >
        {#if dragOver === bed.id}
          <div class="pointer-events-none absolute inset-0 z-10 flex items-center justify-center rounded-card border-2 border-dashed border-primary bg-background/80 text-sm font-medium">
            Drop G-code or the saved .3mf on {bed.name}
          </div>
        {/if}
        <Card density="compact" tone={bed.status === 'finished' ? 'attention' : 'default'}>
          <CardContent class={['flex flex-col', compact ? 'gap-2' : 'gap-3']}>
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <span class="min-w-0 truncate font-medium" title={bed.name}>{bed.name}</span>
              <Badge variant={STATUS_TONE[stageOf(bed)] ?? 'default'}>{stageText(bed)}</Badge>
              {#if bed.material}<MaterialPill name={bed.material} choice={byName.get(bed.material)} />{/if}
              {#if bed.model}<Badge variant="outline" size="sm">Sliced for {bed.model}</Badge>{/if}
              {#if bed.checks?.some((c) => c.level === 'warning')}
                <Badge variant="warning" size="sm">{bed.checks.filter((c) => c.level === 'warning').length} to check</Badge>
              {/if}
              {#if hasMap(bed) && bed.status !== 'reviewed' && bed.status !== 'archived'}
                <Button
                  class="ms-auto"
                  variant={plateOpen[bed.id] ? 'secondary' : 'ghost'}
                  size="sm"
                  aria-pressed={!!plateOpen[bed.id]}
                  onclick={() => (plateOpen[bed.id] = !plateOpen[bed.id])}
                >
                  <PlateIcon aria-hidden="true" /> Plate
                </Button>
              {/if}
            </div>
            {#if bed.gcode}
              <span class="-mt-1 flex min-w-0 gap-1 text-xs text-muted-foreground">
                <span class="min-w-0 truncate" title={bed.gcode.name}>{bed.gcode.name}</span>
                <span class="shrink-0 whitespace-nowrap">· {formatDuration(bed.gcode.seconds)}{bed.gcode.grams ? ` · ${Math.round(bed.gcode.grams)} g` : ''}</span>
              </span>
            {/if}

            <ul class={['flex flex-wrap', compact ? 'gap-1 text-[11px]' : 'gap-1.5 text-xs']}>
              {#each bed.parts as p (p.part_id)}
                <li
                  class={[
                    'flex max-w-full min-w-0 items-center gap-1 rounded-badge border px-1.5',
                    compact ? 'py-0' : 'py-0.5',
                    p.result === 'reprint' ? 'border-destructive text-destructive-text' : 'border-border',
                    p.object_id !== undefined && litIn(bed) === p.object_id && 'bg-primary/10 ring-2 ring-primary',
                  ]}
                  title="{p.title}, {p.requester}{p.settings ? ` · ${settingsLine({ ...p.settings, copies: 1 })}` : ''}{p.object ? ` · object ${p.object}` : ' · no object matched in the G-code'}"
                >
                  <span class="shrink-0 text-muted-foreground">{p.label}</span>
                  <PartName
                    name={partLabel(p)}
                    requestId={p.request_id}
                    fileId={p.file_id}
                    colour={byName.get(p.material || p.choices[0] || bed.material || '')?.color}
                    class={p.result === 'dropped' || p.result === 'again' ? 'line-through' : ''}
                    onhover={(on) => hoverPart(bed, p, on)}
                  />
                  {#if p.object_id !== undefined && bed.status !== 'draft'}<span class="shrink-0 text-muted-foreground tabular-nums" title="Object {p.object_id} on the printer">({p.object_id})</span>{/if}
                  {#if p.cancelled}<span class="shrink-0 text-destructive-text" title="Skipped on the printer">✕</span>{/if}
                  {#if !p.object && bed.gcode}<TriangleAlertIcon class="size-3 text-warning-text" aria-label="no object matched" />{/if}
                  {#if stalePart(p, bed.status)}
                    <CircleAlertIcon class="size-3.5 text-warning-text" aria-label={stalePart(p, bed.status)}>
                      <title>{stalePart(p, bed.status)} Check before printing it.</title>
                    </CircleAlertIcon>
                  {/if}
                  {#if p.result === 'dropped'}<span class="text-muted-foreground">· not printed{p.cancelled ? ', skipped on the printer' : ''}</span>{/if}
                  {#if p.result === 'again'}<span class="text-muted-foreground">· to print again{p.cancelled ? ', skipped on the printer' : ''}</span>{/if}
                  {#if (bed.status === 'printing' || bed.status === 'sending') && p.result !== 'dropped' && p.result !== 'again'}
                    <Button variant="ghost" size="icon-sm" class="-me-1 size-5" label="Take {partLabel(p)} off {bed.name}" onclick={() => openDrop(bed, p)}>
                      <XIcon aria-hidden="true" />
                    </Button>
                  {/if}
                </li>
              {/each}
            </ul>

            {#if hasMap(bed) && plateOpen[bed.id] && bed.status !== 'finished' && bed.status !== 'reviewed' && bed.status !== 'archived'}
              <BedMap
                objects={mapOf(bed)}
                bed={bed.gcode?.bed}
                highlight={litIn(bed)}
                onhover={(id) => (hovered = id === undefined ? undefined : { bed: bed.id, object: id })}
                onpick={bed.status === 'printing' || bed.status === 'sending' ? (id) => pickObject(bed, id) : undefined}
              />
            {/if}

            {#if (bed.status === 'draft' || bed.status === 'prepared') && bed.checks?.length}
              <Alert variant={bed.checks.some((c) => c.level === 'warning') ? 'warning' : 'default'}>
                <TriangleAlertIcon aria-hidden="true" />
                <AlertDescription class="flex flex-col gap-1">
                  <span class="font-medium">Check before printing</span>
                  <ul class="flex flex-col gap-0.5 text-sm">
                    {#each bed.checks as c, ci (ci)}
                      <li class={c.level === 'info' ? 'text-muted-foreground' : ''}>
                        {c.source === 'project' ? 'Project: ' : 'G-code: '}{c.text}
                      </li>
                    {/each}
                  </ul>
                </AlertDescription>
              </Alert>
            {/if}

            {#if bed.status === 'draft' || bed.status === 'prepared'}
              {@const warn = conflicts(bed)}
              <div class="flex flex-col gap-2 rounded-input border border-border p-2">
                <button
                  type="button"
                  class="flex items-center gap-2 text-start text-sm font-medium"
                  aria-expanded={isSliceOpen(bed)}
                  onclick={() => (sliceOpen[bed.id] = !isSliceOpen(bed))}
                >
                  {#if isSliceOpen(bed)}<ChevronUpIcon class="size-4" aria-hidden="true" />{:else}<ChevronDownIcon class="size-4" aria-hidden="true" />{/if}
                  What to slice
                  {#if warn.length}<Badge variant="warning" size="sm">{warn.length} to check</Badge>{/if}
                </button>
                {#if isSliceOpen(bed)}
                  {#if bed.material}
                    <span class="flex flex-wrap items-center gap-2 text-sm">Bed material <MaterialPill name={bed.material} choice={byName.get(bed.material)} /></span>
                  {/if}
                  {#each warn as w (w)}
                    <Alert variant="warning"><TriangleAlertIcon aria-hidden="true" /><AlertDescription>{w}</AlertDescription></Alert>
                  {/each}
                  {#each sliceGroups(bed) as group, gi (gi)}
                    <div class="flex flex-col gap-1.5 border-t border-border pt-2 first-of-type:border-0 first-of-type:pt-0">
                      <span class="flex flex-wrap items-center gap-1.5 text-sm">
                        <span class="font-medium">{group.parts.length} part{group.parts.length === 1 ? '' : 's'}</span>
                        {#if group.choices[0]}<MaterialPill name={group.choices[0]} choice={byName.get(group.choices[0])} />{/if}
                        {#if group.choices.length > 1}
                          <span class="text-xs text-muted-foreground">else {group.choices.slice(1).map((c) => byName.get(c)?.label || c).join(', then ')}</span>
                        {/if}
                        {#if group.settings}<span class="text-muted-foreground">· {settingsLine({ ...group.settings, copies: 1 })}</span>{/if}
                      </span>
                      <ul class="flex flex-col gap-1 ps-1 text-xs">
                        {#each group.parts as p (p.part_id)}
                          <li class="flex flex-col gap-0.5">
                            <span class="flex min-w-0 flex-wrap items-center gap-1.5">
                              <span class="text-muted-foreground">{p.label}</span>
                              <PartName name={partLabel(p)} requestId={p.request_id} fileId={p.file_id} class="font-medium" />
                              <span class="min-w-0 truncate text-muted-foreground">{p.requester}</span>
                              {#if p.needed_by}<Badge variant="warning" size="sm">by {p.needed_by}</Badge>{/if}
                            </span>
                            {#if p.description}<span class="line-clamp-2 text-muted-foreground" title={p.description}>“{p.description}”</span>{/if}
                            {#if p.notes}<span class="line-clamp-2 text-muted-foreground" title={p.notes}>Request: {p.notes}</span>{/if}
                            {#each p.answers ?? [] as a (a.id)}<span class="text-muted-foreground">{a.label}: {a.text}</span>{/each}
                          </li>
                        {/each}
                      </ul>
                    </div>
                  {/each}
                {/if}
              </div>
            {/if}

            {#if bed.status !== 'archived' && (!compact || bed.status === 'draft' || bed.status === 'prepared')}
              <div class="flex flex-col gap-2 rounded-input border border-border p-2">
                <div class="flex min-w-0 flex-wrap items-center gap-2">
                  <FileBoxIcon class="size-4 text-muted-foreground" aria-hidden="true" />
                  {#if bed.project}
                    <span class="min-w-0 truncate text-sm">{bed.project.name}</span>
                    <span class="text-xs text-muted-foreground">
                      {formatSize(bed.project.size)} · {bed.project.generated ? 'written by the server' : `saved by ${bed.project.by.replace(/^user:/, '')}`}
                      · {formatWhen(bed.project.at)}
                    </span>
                  {:else}
                    <span class="text-sm text-muted-foreground">No PrusaSlicer project yet</span>
                  {/if}
                </div>
                {#if bed.project?.skipped?.length}
                  <p class="text-xs text-warning-text">Left out, add by hand: {bed.project.skipped.map((s) => s.split(':')[0]).join(', ')}</p>
                {/if}
                {#if bed.project?.outside?.length}
                  <p class="text-xs text-warning-text">Too much for one bed; beside it: {bed.project.outside.join(', ')}</p>
                {/if}
                <div class="flex flex-wrap items-center gap-2">
                  <Button size="sm" variant={bed.gcode ? 'secondary' : 'default'} disabled={busy} onclick={() => openProject(bed)}>
                    Open in PrusaSlicer
                  </Button>
                  {#if bed.project && !bed.project.generated}
                    <Button size="sm" variant="ghost" disabled={busy} onclick={() => openProject(bed, true)}>New project from the parts</Button>
                  {:else if bed.project}
                    <Button size="sm" variant="ghost" onclick={() => downloadProject(bed)}>Download again</Button>
                  {/if}
                  <Button size="sm" variant="ghost" disabled={busy} onclick={() => document.getElementById(`files-${bed.id}`)?.click()}>
                    <UploadIcon aria-hidden="true" /> Upload the saved project
                  </Button>
                </div>
              </div>
            {/if}

            {#if progress[bed.id] !== undefined}
              <div class="flex flex-col gap-1">
                <span class="text-xs text-muted-foreground">Uploading {uploading[bed.id]}…</span>
                <Progress value={(progress[bed.id] ?? 0) * 100} aria-label="Upload of {uploading[bed.id]}" />
              </div>
            {/if}

            <div class="flex flex-wrap items-center gap-2">
              {#if bed.status === 'draft' || bed.status === 'prepared'}
                {#if bed.status === 'prepared' && bed.gcode}
                  <Button size="sm" disabled={busy} onclick={() => (sendingFrom = sendingFrom === bed.id ? undefined : bed.id)}>
                    <SendIcon aria-hidden="true" /> Send to printer
                  </Button>
                {/if}
                <Button variant={bed.gcode ? 'ghost' : 'secondary'} size="sm" disabled={busy} onclick={() => document.getElementById(`files-${bed.id}`)?.click()}>
                  <UploadIcon aria-hidden="true" /> {bed.gcode ? 'Replace G-code and project' : 'Upload G-code and project'}
                </Button>
                <input
                  id="files-{bed.id}"
                  class="hidden"
                  type="file"
                  multiple
                  accept=".bgcode,.gcode,.gco,.g,.3mf"
                  onchange={(e) => pickedFiles(bed, e.currentTarget)}
                />
                <Button variant="ghost" size="sm" onclick={() => startEdit(bed)}>Change parts</Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onclick={() =>
                    (confirm = {
                      title: `Give up ${bed.name}?`,
                      text: 'Its parts go back to waiting for a bed.',
                      label: 'Give up',
                      run: () => api.archiveBed(bed.id),
                    })}
                >
                  Give up
                </Button>
              {:else if bed.status === 'sending' || bed.status === 'printing'}
                {@const device = deviceOf(bed.device)}
                <div class="flex w-full flex-col gap-2">
                  <div class="flex flex-wrap items-center gap-2 text-sm">
                    <span class="font-medium">{device?.name ?? bed.device ?? 'A printer'}</span>
                    {#if device}
                      <span class="text-xs text-muted-foreground">{device.model}</span>
                      <Badge variant={STATE_TONE[stateOf(device)] ?? 'secondary'} size="sm">{stateOf(device)}</Badge>
                    {/if}
                    <span class="text-xs text-muted-foreground">Started {formatWhen(bed.started_at)} by {bed.started_by?.replace(/^user:/, '')}</span>
                  </div>
                  {#if device && numberAt(device, JOB_PROGRESS_PATH) !== undefined}
                    <Progress value={numberAt(device, JOB_PROGRESS_PATH)} aria-label="Progress of {bed.name}" />
                  {/if}
                  {#if showCameras && device?.connected && cameraSrc(device, tick)}
                    <img class="aspect-video w-full max-w-md rounded-input bg-black object-contain" src={cameraSrc(device, tick)} alt="Camera of {device.name ?? device.id}" />
                  {/if}
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  onclick={() =>
                    (confirm = {
                      title: `Take ${bed.name} back to prepared?`,
                      text: 'Do this only if the print never started, or was cleared without the server seeing it end.',
                      label: 'Back to prepared',
                      run: () => api.resetBed(bed.id),
                    })}
                >
                  Not printing?
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onclick={() =>
                    (confirm = {
                      title: `Mark ${bed.name} as done?`,
                      text: 'The printer may still be printing it. Check the printer first. The bed then waits for your review, where you tick the parts to reprint.',
                      label: 'Mark as done',
                      run: () => api.finishBed(bed.id),
                    })}
                >
                  Mark as done
                </Button>
              {:else if bed.status === 'finished'}
                <div class="flex w-full flex-col gap-2">
                  <p class="text-xs text-muted-foreground">Ended {formatWhen(bed.ended_at)} ({bed.outcome})</p>
                  <BedReview
                    {bed}
                    ondone={load}
                    objects={mapOf(bed)}
                    showPlate={hasMap(bed) && !!plateOpen[bed.id]}
                    highlight={litIn(bed)}
                    onhighlight={(id) => (hovered = id === undefined ? undefined : { bed: bed.id, object: id })}
                  />
                </div>
              {:else}
                <span class="text-xs text-muted-foreground">Reviewed · {formatWhen(bed.updated_at)}</span>
              {/if}
            </div>

            {#if sendingFrom === bed.id && bed.status === 'prepared'}
              <div class="flex flex-col gap-2 rounded-input border border-border p-2">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-sm font-medium">Send {bed.name} to</span>
                  <Button variant="ghost" size="sm" onclick={() => (sendingFrom = undefined)}>Close</Button>
                </div>
                {#if devices.length === 0}
                  <p class="text-sm text-muted-foreground">This server has no printers.</p>
                {/if}
                <ul class="flex flex-col gap-1.5">
                  {#each offered(bed) as device (device.id)}
                    {@const fit = printerFit(bed.model, device.model)}
                    {@const other = busyWith(device)}
                    <li class={['flex flex-wrap items-center gap-2 rounded-input border border-border p-2', !free(device) && 'opacity-70']}>
                      <span class="flex min-w-0 flex-1 flex-col gap-0.5">
                        <span class="flex flex-wrap items-center gap-2">
                          <span class="font-medium">{device.name ?? device.id}</span>
                          <span class="text-xs text-muted-foreground">{device.model}</span>
                          <Badge variant={STATE_TONE[stateOf(device)] ?? 'secondary'} size="sm">{stateOf(device)}</Badge>
                        </span>
                        {#if fit === 'match'}
                          <span class="text-xs text-success-text">Sliced for this printer</span>
                        {:else if fit === 'other'}
                          <span class="flex items-center gap-1 text-xs text-warning-text">
                            <TriangleAlertIcon class="size-3" aria-hidden="true" /> Sliced for {bed.model}
                          </span>
                        {/if}
                        {#if other}<span class="text-xs text-muted-foreground">Busy with {other.name}</span>{/if}
                      </span>
                      <Button size="sm" disabled={busy || !free(device)} onclick={() => send(bed, device)}>Start</Button>
                    </li>
                  {/each}
                </ul>
              </div>
            {/if}
          </CardContent>
        </Card>
      </li>
{/snippet}

{#snippet waitingList()}
          {#if waiting.length === 0}
            <EmptyState size="sm" icon={LayersIcon} heading="Nothing waits" description="Every approved part is on a bed." />
          {:else}
            {#each waitingAll ? waitingGroups : waitingGroups.slice(0, WAITING_SHOWN) as [requestId, group] (requestId)}
              <div class="flex flex-col gap-1.5 rounded-card border border-border p-3">
                <div class="flex min-w-0 flex-wrap items-center gap-2 text-sm">
                  <span class="font-mono text-xs text-muted-foreground">{group.label}</span>
                  <span class="min-w-0 truncate font-medium" title={group.title}>{group.title}</span>
                  <span class="min-w-0 truncate text-muted-foreground">{group.requester}</span>
                  {#if group.needed}<Badge variant="warning" size="sm">by {group.needed}</Badge>{/if}
                  <Button class="ms-auto" variant="secondary" size="sm" onclick={() => startNew(group.rows)}>New bed from these</Button>
                </div>
                <ul class="flex flex-col gap-1">
                  {#each group.rows as c (c.part.id)}
                    <li class="flex min-w-0 flex-wrap items-center gap-2 text-sm">
                      <PartName name={partLabel(c.part)} requestId={c.request_id} fileId={c.part.file_id} colour={byName.get(c.choices[0] ?? '')?.color} />
                      {#if c.settings}<span class="text-xs text-muted-foreground">{settingsLine({ ...c.settings, copies: 1 })}</span>{/if}
                      {#if c.choices.length}<MaterialPill name={c.choices[0]!} choice={byName.get(c.choices[0]!)} />{/if}
                      {#if c.part.prints > 0}<Badge variant="destructive" size="sm">reprint</Badge>{/if}
                    </li>
                  {/each}
                </ul>
              </div>
            {/each}
            {#if waitingGroups.length > WAITING_SHOWN}
              <div>
                <Button variant="ghost" size="sm" onclick={() => (waitingAll = !waitingAll)}>
                  {waitingAll ? 'Show fewer' : `Show all ${waitingGroups.length} requests`}
                </Button>
              </div>
            {/if}
          {/if}
{/snippet}


<div class="flex flex-col gap-4">
  {#if problem}
    <Alert variant="destructive"><AlertDescription>{problem}</AlertDescription></Alert>
  {/if}

  {#if building}
    <Card>
      <CardHeader>
        <CardTitle>{editId ? 'Change bed' : 'New bed'}</CardTitle>
        <CardDescription>Each part shows the layer height, infill and supports its requester asked for.</CardDescription>
      </CardHeader>
      <CardContent class="flex flex-col gap-4">
        <div class="grid gap-3 @lg:grid-cols-2">
          <div class="flex flex-col gap-1.5">
            <Label>Material</Label>
            <ChoiceSelect
              label="Material of the bed"
              value={material || '*'}
              items={[{ value: '*', label: 'Any (show every waiting part)' }, ...relevant]}
              onchange={(v) => {
                material = v === '*' ? '' : v;
                void loadCandidates();
              }}
            />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="bed-note">Note</Label>
            <TextInput id="bed-note" placeholder="Optional" bind:value={note} />
          </div>
        </div>

        {#if groups.length === 0}
          <EmptyState size="sm" icon={LayersIcon} heading="Nothing waits" description="No approved part waits for {material || 'a bed'}." />
        {/if}
        <ul class="flex flex-col gap-2">
          {#each groups as [requestId, group] (requestId)}
            <li class="flex flex-col gap-2 rounded-card border border-border p-3">
              <div class="flex flex-wrap items-center gap-2 text-sm">
                <span class="font-mono text-xs text-muted-foreground">{group.label}</span>
                <span class="min-w-0 truncate font-medium" title={group.title}>{group.title}</span>
                <span class="min-w-0 truncate text-muted-foreground">{group.requester}</span>
                {#if group.needed}<Badge variant="warning" size="sm">by {group.needed}</Badge>{/if}
                <Button variant="link" size="sm" onclick={() => group.rows.forEach((r) => (chosen[key(r.request_id, r.part.id)] = true))}>
                  Pick all
                </Button>
              </div>
              {#if group.notes}<p class="text-xs whitespace-pre-wrap text-muted-foreground">{group.notes}</p>{/if}
              <div class="flex flex-col gap-1.5">
                {#each group.rows as c (c.part.id)}
                  <Label class="flex flex-wrap items-center gap-2 font-normal">
                    <Checkbox
                      checked={!!chosen[key(c.request_id, c.part.id)]}
                      onCheckedChange={(on: boolean) => (chosen[key(c.request_id, c.part.id)] = on)}
                    />
                    <PartName name={partLabel(c.part)} requestId={c.request_id} fileId={c.part.file_id} class="font-medium" />
                    {#if c.settings}<span class="text-xs text-muted-foreground">{settingsLine({ ...c.settings, copies: 1 })}</span>{/if}
                    {#if material && !c.first && c.choices.length}<Badge variant="outline" size="sm">backup material</Badge>{/if}
                    {#if !material && c.choices.length}<MaterialPill name={c.choices[0]!} choice={byName.get(c.choices[0]!)} />{/if}
                  </Label>
                {/each}
              </div>
            </li>
          {/each}
        </ul>

        {#if mixed}
          <Alert variant="warning">
            <TriangleAlertIcon aria-hidden="true" />
            <AlertDescription>The picked parts asked for different settings. Slice them with per-object settings, or split the bed.</AlertDescription>
          </Alert>
        {/if}

        <div class="flex flex-wrap items-center gap-2">
          <Button disabled={busy || picked === 0} pending={busy} onclick={save}>Save bed with {picked} part{picked === 1 ? '' : 's'}</Button>
          <Button variant="ghost" onclick={() => (building = false)}>Cancel</Button>
        </div>
      </CardContent>
    </Card>
  {/if}

  {#if !building}
    <div class="flex gap-3 overflow-x-auto pb-2" role="list" aria-label="Beds by stage">
      <section class="flex w-72 min-w-0 shrink-0 flex-col gap-2 @6xl:w-80" role="listitem" aria-label="Waiting for a bed">
        <h3 class="flex items-center gap-2 text-sm font-semibold">
          Waiting for a bed <Badge variant={waiting.length ? 'warning' : 'secondary'} size="sm">{waiting.length}</Badge>
        </h3>
        <div class="flex max-h-[calc(100dvh-15rem)] min-h-0 flex-col gap-2 overflow-x-hidden overflow-y-auto overscroll-y-contain p-0.5">{@render waitingList()}</div>
      </section>
      {#each COLUMNS as column (column.id)}
        {@const inColumn = bedsIn(column.id)}
        <section class="flex w-72 min-w-0 shrink-0 flex-col gap-2 @6xl:w-80" role="listitem" aria-label={column.label}>
          <h3 class="flex items-center gap-2 text-sm font-semibold">
            {column.label}
            <Badge variant={column.id === 'ready' && inColumn.length ? 'success' : 'secondary'} size="sm">{inColumn.length}</Badge>
            {#if column.id === 'printing'}
              <Label class="ms-auto flex items-center gap-1.5 text-xs font-normal text-muted-foreground">
                <Switch size="sm" checked={showCameras} onCheckedChange={(on: boolean) => (showCameras = on)} /> Cameras
              </Label>
            {/if}
            {#if column.id === 'done' && inColumn.length}
              <Button class="ms-auto" variant="ghost" size="sm" onclick={() => (showDone = !showDone)}>{showDone ? 'Hide' : 'Show'}</Button>
            {/if}
          </h3>
          {#if column.id !== 'done' || showDone}
            <ul class="flex max-h-[calc(100dvh-15rem)] min-h-0 flex-col gap-2 overflow-x-hidden overflow-y-auto overscroll-y-contain p-0.5">
              {#each inColumn as bed (bed.id)}
                {@render bedCard(bed, true)}
              {/each}
            </ul>
            {#if inColumn.length === 0}
              <p class="rounded-card border border-dashed border-border p-3 text-xs text-muted-foreground">No bed {column.label.toLowerCase()}.</p>
            {/if}
          {/if}
        </section>
      {/each}
    </div>
  {/if}

</div>

{#if dropping}
  {@const blocker = cancelBlocker(dropping.bed, dropping.part)}
  <Dialog
    open
    onOpenChange={(open) => {
      if (!open) dropping = undefined;
    }}
  >
    <DialogContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>Take {partLabel(dropping.part)} off {dropping.bed.name}?</DialogTitle>
        <DialogDescription>
          {dropping.part.label} {dropping.part.title}, {dropping.part.requester}{dropping.part.object_id !== undefined
            ? ` · object ${dropping.part.object_id} on the printer`
            : ''}
        </DialogDescription>
      </DialogHeader>
      {#if hasMap(dropping.bed)}
        <BedMap objects={mapOf(dropping.bed)} bed={dropping.bed.gcode?.bed} highlight={dropping.part.object_id} class="max-h-64" />
      {/if}
      <RadioGroup value={dropOutcome} onValueChange={(v: string) => (dropOutcome = v)} aria-label="What happens to the part">
        <Label class="flex items-center gap-2 font-normal"><RadioGroupItem value="again" id="drop-again" />
          <span><strong class="font-medium">Reprint:</strong> gets dropped from the current bed.</span></Label>
        <Label class="flex items-center gap-2 font-normal"><RadioGroupItem value="dropped" id="drop-none" />
          <span><strong class="font-medium">Don't reprint:</strong> gets dropped from its request.</span></Label>
      </RadioGroup>
      <div class="flex flex-col gap-1">
        <Label class="flex items-start gap-2 font-normal">
          <Checkbox checked={dropCancel} disabled={blocker !== ''} onCheckedChange={(on: boolean) => (dropCancel = on)} />
          <span>Also cancel the object on the printer</span>
        </Label>
        <p class="ps-6 text-xs text-muted-foreground">{blocker || 'The printer skips the object for the rest of the print.'}</p>
      </div>
      <DialogFooter>
        <Button variant="ghost" onclick={() => (dropping = undefined)}>Cancel</Button>
        <Button variant="destructive" disabled={busy} pending={busy} onclick={confirmDrop}>Take it off</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
{/if}

{#if confirm}
  <ConfirmDialog
    open
    onOpenChange={(open) => {
      if (!open) confirm = undefined;
    }}
    title={confirm.title}
    description={confirm.text}
    confirmLabel={confirm.label}
    variant={confirm.label === 'Start' && !confirm.destructive ? 'confirm' : 'destructive'}
    onConfirm={() => {
      const run = confirm!.run;
      confirm = undefined;
      void act(run);
    }}
  />
{/if}
