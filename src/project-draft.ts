import type { ProjectCardEx, ProjectMetaInputEx, Stage } from "./bridge";

export type ManualValues = {
  stage: Stage;
  tags: string;
  notes: string;
  nextStep: string;
  pinned: boolean;
  focus: boolean;
  blocked: boolean;
  blockerNote: string;
};

type ManualSnapshot = { revision: string; values: ManualValues };

export type ProjectDraft = {
  id: number;
  base: ManualSnapshot;
  values: ManualValues;
  newer: ManualSnapshot | null;
};

export function manualValues(project: ProjectCardEx): ManualValues {
  return {
    stage: project.stage,
    tags: project.tags.join(", "),
    notes: project.notes,
    nextStep: project.nextStep,
    pinned: project.pinned,
    focus: Boolean(project.focus),
    blocked: Boolean(project.blocked),
    blockerNote: project.blockerNote ?? "",
  };
}

function manualSnapshot(project: ProjectCardEx): ManualSnapshot {
  return { revision: project.manualRevision, values: manualValues(project) };
}

export function newProjectDraft(project: ProjectCardEx): ProjectDraft {
  const base = manualSnapshot(project);
  return { id: project.id, base, values: { ...base.values }, newer: null };
}

export function draftDirty(draft: ProjectDraft): boolean {
  const { values, base } = draft;
  return (Object.keys(values) as Array<keyof ManualValues>).some((key) => values[key] !== base.values[key]);
}

export function observeManualUpdate(draft: ProjectDraft, project: ProjectCardEx): ProjectDraft {
  if (draft.id !== project.id || !draftDirty(draft)) return newProjectDraft(project);
  const snapshot = manualSnapshot(project);
  return { ...draft, newer: snapshot.revision === draft.base.revision ? null : snapshot };
}

export function rebaseDraft(
  draft: ProjectDraft,
  base: ManualSnapshot,
  keepEdits: boolean,
  comparedWith = draft.base.values,
): ProjectDraft {
  const saved = base.values;
  const { values } = draft;
  return {
    id: draft.id,
    base,
    newer: null,
    values: keepEdits
      ? {
          stage: values.stage !== comparedWith.stage ? values.stage : saved.stage,
          tags: values.tags !== comparedWith.tags ? values.tags : saved.tags,
          notes: values.notes !== comparedWith.notes ? values.notes : saved.notes,
          nextStep: values.nextStep !== comparedWith.nextStep ? values.nextStep : saved.nextStep,
          pinned: values.pinned !== comparedWith.pinned ? values.pinned : saved.pinned,
          focus: values.focus !== comparedWith.focus ? values.focus : saved.focus,
          blocked: values.blocked !== comparedWith.blocked ? values.blocked : saved.blocked,
          blockerNote: values.blockerNote !== comparedWith.blockerNote ? values.blockerNote : saved.blockerNote,
        }
      : { ...saved },
  };
}

export function acceptOwnSave(draft: ProjectDraft, project: ProjectCardEx, submitted: ManualValues): ProjectDraft {
  return rebaseDraft(draft, manualSnapshot(project), true, submitted);
}

export function projectMetaInput(
  id: number,
  values: ManualValues,
  revision: string,
  base?: ManualValues,
): ProjectMetaInputEx {
  const payload: ProjectMetaInputEx = {
    id,
    stage: values.stage,
    tags: values.tags
      .split(/[,，、;；\n]/)
      .map((tag) => tag.trim())
      .filter(Boolean),
    notes: values.notes,
    nextStep: values.nextStep,
    pinned: values.pinned,
    ifUnchanged: revision,
  };
  if (!base || values.focus !== base.focus) payload.focus = values.focus;
  if (!base || values.blocked !== base.blocked) payload.blocked = values.blocked;
  if (!base || values.blockerNote !== base.blockerNote) payload.blockerNote = values.blockerNote;
  return payload;
}
