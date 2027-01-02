import { useState, type ReactNode } from "react";
import {
  Availability,
  Avatar,
  Box,
  BentoCard,
  BentoGrid,
  BulkBar,
  Button,
  Card,
  CardGrid,
  CatalogIcon,
  Checkbox,
  ChoiceCard,
  ChoiceGrid,
  ConfirmButton,
  CopyButton,
  CopyIconButton,
  DetailsDialog,
  Dialog,
  DialogActions,
  Dot,
  Drawer,
  EditorAside,
  EditorBar,
  EditorPanel,
  EditorShell,
  EmptyState,
  FactList,
  Field,
  FlowArrow,
  FlowCanvas,
  FlowChip,
  FlowConnector,
  FlowList,
  FlowNode,
  FlowStrip,
  FlowCard,
  FormGrid,
  Hint,
  Input,
  Layer,
  LogViewer,
  Modal,
  NativeDialog,
  Notice,
  PageHeader,
  PanelBoundary,
  PickList,
  ProfileHero,
  ProgressBar,
  Radio,
  Row,
  RowActions,
  RowMenu,
  SecurityMeter,
  SegmentedTabs,
  Select,
  ZoneSelect,
  SelectBox,
  SettingRow,
  Stack,
  StatusBadge,
  StatusList,
  StepCard,
  Switch,
  Table,
  Tag,
  Text,
  Textarea,
  WelcomeHero,
  WidgetGroup,
  WidgetOption,
} from "./index";

export interface ComponentExample {
  name: string;
  exports: string[];
  render: () => ReactNode;
}

const noop = () => {};

function NativeDialogPreview() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)}>Open Native Dialog</Button>
      {open && (
        <Layer>
          <NativeDialog labelledBy="ex-native" onClose={() => setOpen(false)} onSubmit={(e) => { e.preventDefault(); setOpen(false); }}>
            <h2 id="ex-native">Native dialog</h2>
            <Button type="submit">OK</Button>
          </NativeDialog>
        </Layer>
      )}
    </>
  );
}

function DialogsPreview() {
  const [open, setOpen] = useState(false);
  return (
    <div style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center" }}>
      <Button onClick={() => setOpen(true)}>Open Dialog Preview</Button>
      <DialogActions><Button onClick={noop}>Action</Button></DialogActions>
      <NativeDialogPreview />
      {open && (
        <Layer>
          <Modal labelId="ex-modal" onClose={() => setOpen(false)}>
            <Dialog title="Dialog" onClose={() => setOpen(false)} onSubmit={() => setOpen(false)} cancelLabel="Cancel" submitLabel="OK">
              <DetailsDialog title="Details" onClose={() => setOpen(false)}>Body</DetailsDialog>
            </Dialog>
          </Modal>
        </Layer>
      )}
    </div>
  );
}

// Data-driven examples for every UI component exported from components/index.ts (#862).
export const COMPONENT_EXAMPLES: ComponentExample[] = [
  {
    name: "Button",
    exports: ["Button", "ConfirmButton"],
    render: () => (
      <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
        <Button>Default</Button>
        <Button variant="primary">Primary</Button>
        <Button variant="cta">CTA</Button>
        <Button variant="action">Action</Button>
        <Button variant="danger">Danger</Button>
        <Button variant="link">Link</Button>
        <Button disabled>Disabled</Button>
        <Button aria-busy="true">Busy</Button>
        <ConfirmButton label="Confirm" message="Confirm action?" confirmLabel="Yes" onConfirm={noop} />
      </div>
    ),
  },
  {
    name: "Controls",
    exports: ["Input", "Select", "Textarea", "Checkbox", "Radio", "ZoneSelect"],
    render: () => (
      <FormGrid>
        <Field label="Input" id="ex-input">
          <Input id="ex-input" defaultValue="127.0.0.1" />
        </Field>
        <Field label="Input (invalid)" id="ex-input-err" error="Invalid value">
          <Input id="ex-input-err" aria-invalid="true" defaultValue="bad" />
        </Field>
        <Field label="Time zone" id="ex-zone">
          <ZoneSelect id="ex-zone" value="" defaultLabel="Not chosen" onChange={noop} />
        </Field>
        <Field label="Select" id="ex-select">
          <Select id="ex-select" options={[{ value: "a", label: "Alpha" }, { value: "b", label: "Beta" }]} />
        </Field>
        <Field label="Textarea" id="ex-textarea">
          <Textarea id="ex-textarea" rows={2} defaultValue="Line 1" />
        </Field>
        <Checkbox label="Checkbox" defaultChecked />
        <Radio name="ex-radio" label="Radio" defaultChecked />
      </FormGrid>
    ),
  },
  {
    name: "Field & SettingRow",
    exports: ["Field", "FormGrid", "Hint", "SettingRow", "Switch"],
    render: () => (
      <>
        <SettingRow id="ex-switch" label="Feature switch" hint="Turns a feature on or off.">
          <Switch id="ex-switch" checked onChange={noop} />
        </SettingRow>
        <Hint>Helper hint text.</Hint>
        <Hint variant="section">A grey line that introduces a block.</Hint>
        <Hint variant="fine">A small, faint line.</Hint>
      </>
    ),
  },
  {
    name: "Card & PageHeader",
    exports: ["Card", "CardGrid", "PageHeader", "PanelBoundary"],
    render: () => (
      <PanelBoundary name="Example">
        <PageHeader title="Example Page" subtitle="Page subtitle" />
        <Card title="Ruled Card" description="Card description" variant="ruled">
          Card body
        </Card>
        <CardGrid>
          <Card title="One card">Body</Card>
          <Card title="Another card">Body</Card>
        </CardGrid>
      </PanelBoundary>
    ),
  },
  {
    name: "Notice, StatusBadge & Tag",
    exports: ["Notice", "StatusBadge", "StatusList", "Tag"],
    render: () => (
      <div style={{ display: "grid", gap: 8 }}>
        <Notice kind="info" box>Info notice</Notice>
        <Notice kind="success" box>Success notice</Notice>
        <Notice kind="warn" box>Warning notice</Notice>
        <Notice kind="error" box>Error notice</Notice>
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
          <StatusBadge state="ok">Connected</StatusBadge>
          <StatusBadge state="warn">Stale</StatusBadge>
          <StatusBadge state="offline">Offline</StatusBadge>
          <StatusList items={[{ key: 1, tone: "ok", word: "ok", children: "Trigger checked", details: ["Step 1"] }]} />
          <Tag variant="lock">Locked</Tag>
        </div>
      </div>
    ),
  },
  {
    name: "Availability",
    exports: ["Availability"],
    render: () => (
      <div style={{ display: "grid", gap: 8 }}>
        <Availability state="unavailable" reason="Switched off in Settings." />
        <Availability state="alpha" reason="Partly built." />
        <Availability state="beta" reason="Partly built." />
      </div>
    ),
  },
  {
    name: "Table, FactList & EmptyState",
    exports: ["Table", "FactList", "EmptyState"],
    render: () => (
      <div style={{ display: "grid", gap: 12 }}>
        <FactList mono items={[{ name: "version", value: "1.0.0" }, { name: "arch", value: "amd64" }]} />
        <Table
          rows={[{ id: "1", name: "node-1" }]}
          rowKey={(r) => r.id}
          columns={[{ key: "name", header: "Name", render: (r) => r.name }]}
        />
        <EmptyState title="Nothing here">No items to display.</EmptyState>
      </div>
    ),
  },
  {
    name: "SegmentedTabs & PickList",
    exports: ["SegmentedTabs", "PickList"],
    render: () => (
      <div style={{ display: "grid", gap: 12 }}>
        <SegmentedTabs
          kind="buttons"
          label="Example tabs"
          value="one"
          onChange={noop}
          items={[{ id: "one", label: "One", count: 2 }, { id: "two", label: "Two" }]}
        />
        <PickList
          items={[{ id: "pkg1", label: "curl", detail: "8.5.0" }, { id: "pkg2", label: "git", detail: "2.43.0" }]}
          selected={new Set(["pkg1"])}
          onChange={noop}
          ariaLabel="Packages"
          searchLabel="Filter..."
          clearLabel="Clear"
          shortcuts={[{ label: "All", ids: ["pkg1", "pkg2"] }]}
          empty="None"
        />
      </div>
    ),
  },
  {
    name: "Copy & Row Actions",
    exports: ["CopyButton", "CopyIconButton", "RowActions", "RowMenu"],
    render: () => (
      <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
        <CopyButton text="sample" label="Copy" />
        <CopyIconButton text="sample" label="Copy icon" />
        <RowActions name="node-1">
          <Button>Edit</Button>
        </RowActions>
        <RowMenu name="node-1" label="More">
          <Button>Inspect</Button>
        </RowMenu>
      </div>
    ),
  },
  {
    name: "Dialogs & Modals",
    exports: ["Dialog", "DialogActions", "Modal", "DetailsDialog", "Layer", "NativeDialog"],
    render: () => <DialogsPreview />,
  },
  {
    name: "Avatar, ProfileHero, ChoiceCard, SecurityMeter & WelcomeHero",
    exports: ["Avatar", "ProfileHero", "ChoiceCard", "ChoiceGrid", "SecurityMeter", "WelcomeHero"],
    render: () => (
      <div style={{ display: "grid", gap: 12 }}>
        <ProfileHero name="Admin" line="admin" avatar={<Avatar initials="AD" />} />
        <ChoiceGrid>
          <ChoiceCard name="Option A" description="First choice" selected onSelect={noop} />
          <ChoiceCard name="Option B" description="Second choice" onSelect={noop} />
        </ChoiceGrid>
        <SecurityMeter tone="ok" title="Two-factor enabled" text="Strong protection" />
        <WelcomeHero title="Welcome" subtitle="Server fleet" />
      </div>
    ),
  },
  {
    name: "Bento & Widgets",
    exports: ["BentoGrid", "BentoCard", "WidgetGroup", "WidgetOption"],
    render: () => (
      <div style={{ display: "grid", gap: 12 }}>
        <BentoGrid>
          <BentoCard title="CPU" span={4} height={1}>12%</BentoCard>
        </BentoGrid>
        <WidgetGroup name="Core" color="var(--accent)">
          <WidgetOption id="cpu" title="CPU" description="Processor usage" enabled onToggle={noop} />
        </WidgetGroup>
      </div>
    ),
  },
  {
    name: "Bulk Selection",
    exports: ["SelectBox", "BulkBar", "ProgressBar"],
    render: () => (
      <div style={{ display: "grid", gap: 8 }}>
        <SelectBox checked onChange={noop} label="Select server" />
        <BulkBar
          label="Bulk actions"
          selectAll="Select all"
          allChecked={false}
          someChecked
          onToggleAll={noop}
          count={2}
          countText="2 selected"
          clearText="Clear"
          onClear={noop}
        >
          <Button>Update</Button>
        </BulkBar>
        <ProgressBar label="Progress" text="65%" percent={65} />
        <ProgressBar label="Step" tone="step" text="Installing" announce="text" />
      </div>
    ),
  },
  {
    name: "Flow & Editor",
    exports: [
      "FlowCard",
      "FlowList",
      "FlowStrip",
      "FlowArrow",
      "FlowChip",
      "FlowCanvas",
      "FlowNode",
      "FlowConnector",
      "EditorShell",
      "EditorAside",
      "EditorPanel",
      "EditorBar",
      "StepCard",
    ],
    render: () => (
      <div style={{ display: "grid", gap: 12 }}>
        <FlowList>
          <FlowCard title="Daily update" meta="03:00" badge={<StatusBadge state="ok">On</StatusBadge>}>
            <FlowStrip>
              <FlowChip variant="trigger">Daily</FlowChip>
              <FlowArrow />
              <FlowChip variant="action">Notify</FlowChip>
            </FlowStrip>
          </FlowCard>
        </FlowList>
        <FlowCanvas label="Automation flow">
          <FlowNode variant="trigger" kind="trigger" title="Trigger" detail="Schedule" />
          <FlowConnector />
          <FlowNode variant="action" kind="action" title="Action" detail="Send" />
        </FlowCanvas>
        <EditorShell>
          <EditorAside><StepCard label="Step 1">Config</StepCard></EditorAside>
          <EditorPanel><EditorBar label="Toolbar" action={<Button>Save</Button>} /></EditorPanel>
        </EditorShell>
      </div>
    ),
  },
  {
    name: "LogViewer",
    exports: ["LogViewer"],
    render: () => (
      <LogViewer
        label="Logs"
        followLabel="Follow"
        follow={false}
        onFollowChange={noop}
        lines={[
          { id: 1, level: "info", text: "hub started" },
          { id: 2, level: "warn", text: "agent reconnecting" },
        ]}
        empty="No logs"
      />
    ),
  },
  {
    name: "Drawer",
    exports: ["Drawer"],
    render: () => (
      <Drawer open={false} onClose={noop} side="left" title="Disk drawer" subtitle="NVMe · hub">
        <Text tone="muted" small>Left or right slide-over drawer</Text>
      </Drawer>
    ),
  },
  {
    name: "Layout & Text",
    exports: ["Box", "Row", "Stack", "Text", "Dot", "CatalogIcon"],
    render: () => (
      <Stack gap={8}>
        <Row gap={8} align="center">
          <Dot color="var(--accent-mesh)" />
          <Text mono>web-1</Text>
          <Text tone="muted" small>a quiet note</Text>
        </Row>
        <Box mt={4}>
          <CatalogIcon name="Disks" color="#38bdf8" />
        </Box>
      </Stack>
    ),
  },
];
