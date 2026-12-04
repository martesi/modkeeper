import { getDefaultStore, Provider } from 'jotai'
import { Window } from 'happy-dom'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterAll, afterEach, beforeEach, expect, test } from 'vitest'
import {
  libraryWorkspaceAtom,
  pendingTasksAtom,
  taskResultAtom,
} from '../../state/library-state'
import { getMockWorkspace, setMockWorkspace } from '../../data/example-data'
import { installWailsMock } from '@/wails/mock'
import type { SetDeploymentPolicyInput } from '@/wails/contract'
import { handleWorkspaceEvent } from '../../app/redesign-initializers'
import { clearTaskHistory } from '../../data/task-history'
const browserWindow = new Window()
const originalGlobals = new Map<string, PropertyDescriptor | undefined>()
for (const [name, value] of Object.entries({
  window: browserWindow,
  document: browserWindow.document,
  navigator: browserWindow.navigator,
  HTMLElement: browserWindow.HTMLElement,
  KeyboardEvent: browserWindow.KeyboardEvent,
  HTMLFormElement: browserWindow.HTMLFormElement,
  Element: browserWindow.Element,
  Node: browserWindow.Node,
  NodeFilter: browserWindow.NodeFilter,
  DocumentFragment: browserWindow.DocumentFragment,
  Event: browserWindow.Event,
  EventTarget: browserWindow.EventTarget,
  MouseEvent: browserWindow.MouseEvent,
  CustomEvent: browserWindow.CustomEvent,
  MutationObserver: browserWindow.MutationObserver,
  getComputedStyle: browserWindow.getComputedStyle.bind(browserWindow),
  IS_REACT_ACT_ENVIRONMENT: true,
})) {
  originalGlobals.set(name, Object.getOwnPropertyDescriptor(globalThis, name))
  Object.defineProperty(globalThis, name, {
    configurable: true,
    value,
    writable: true,
  })
}

let root: Root | null = null
let container: HTMLDivElement
let store: ReturnType<typeof getDefaultStore>
let previousMockWorkspace = getMockWorkspace()
let syncTaskSequence = 0
let trackedTask: { taskId: string; libraryId: string } | null = null

beforeEach(async () => {
  previousMockWorkspace = structuredClone(getMockWorkspace())
  const workspace = structuredClone(getMockWorkspace())
  for (const entry of workspace.libraries) {
    if ('id' in entry) entry.hostRuntime = 'wsl'
  }
  setMockWorkspace(workspace)
  store = getDefaultStore()
  store.set(libraryWorkspaceAtom, workspace)
  document.body.replaceChildren()
  container = document.createElement('div')
  document.body.append(container)
  const { ManageLibraryDialog } = await import('./manage-library-dialog')
  root = createRoot(container)
  await act(async () =>
    root?.render(
      createElement(
        Provider,
        { store },
        createElement(ManageLibraryDialog, {
          open: true,
          onOpenChange: () => {},
        }),
      ),
    ),
  )
})

afterEach(async () => {
  try {
    await act(async () => root?.unmount())
  } finally {
    root = null
    try {
      try {
        if (trackedTask) {
          store.set(pendingTasksAtom, [])
          handleWorkspaceEvent({
            type: 'sync_completed',
            taskId: trackedTask.taskId,
            libraryId: trackedTask.libraryId,
            failures: [],
            status: 'success',
            workspace: getMockWorkspace(),
          })
        }
      } finally {
        try {
          store.set(pendingTasksAtom, [])
          store.set(taskResultAtom, null)
          clearTaskHistory()
        } finally {
          try {
            store.set(libraryWorkspaceAtom, null)
          } finally {
            trackedTask = null
          }
        }
      }
    } finally {
      try {
        setMockWorkspace(previousMockWorkspace)
      } finally {
        document.body.replaceChildren()
      }
    }
  }
})

async function renderWorkspace(workspace: ReturnType<typeof getMockWorkspace>) {
  await act(async () => root?.unmount())
  store = getDefaultStore()
  store.set(libraryWorkspaceAtom, workspace)
  root = createRoot(container)
  const { ManageLibraryDialog } = await import('./manage-library-dialog')
  await act(async () =>
    root?.render(
      createElement(
        Provider,
        { store },
        createElement(ManageLibraryDialog, {
          open: true,
          onOpenChange: () => {},
        }),
      ),
    ),
  )
}

afterAll(() => {
  for (const [name, descriptor] of originalGlobals) {
    if (descriptor) Object.defineProperty(globalThis, name, descriptor)
    else Reflect.deleteProperty(globalThis, name)
  }
  browserWindow.happyDOM.abort()
})

test('keeps runtime and deployment controls available in WSL', () => {
  const selects =
    document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')
  expect(selects).toHaveLength(2)
  expect(selects[0]?.disabled).toBe(false)
  expect(selects[1]?.disabled).toBe(false)
})

test('policy selectors do not depend on host runtime detection', async () => {
  const workspace = structuredClone(getMockWorkspace())
  for (const entry of workspace.libraries) {
    if ('id' in entry) entry.hostRuntime = 'unknown'
  }
  setMockWorkspace(workspace)
  await renderWorkspace(workspace)
  const selects =
    document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')
  expect(selects).toHaveLength(2)
  expect(selects[0]?.disabled).toBe(false)
  expect(selects[1]?.disabled).toBe(false)
})

test.each([
  ['windows', 'copy', 'Copy'],
  ['windows', 'link', 'Symbolic link'],
  ['linux', 'copy', 'Copy'],
  ['linux', 'link', 'Symbolic link'],
] as const)(
  'saves %s target with explicit %s deployment choice',
  async (target, method, label) => {
    const workspace = structuredClone(getMockWorkspace())
    const active = workspace.libraries.find(
      (entry) => 'id' in entry && entry.id === workspace.activeLibraryId,
    )
    expect(active && 'id' in active).toBe(true)
    if (!active || !('id' in active)) return
    active.hostRuntime = 'unknown'
    active.targetRuntime = 'windows'
    active.deploymentMethod = 'copy-first'
    setMockWorkspace(workspace)
    await renderWorkspace(workspace)

    let submitted:
      | { libraryId: string; targetRuntime: string; deploymentMethod: string }
      | undefined
    const uninstall = installWailsMock({
      commands: {
        setDeploymentPolicy: (input: SetDeploymentPolicyInput) => {
          submitted = input
          const saved = structuredClone(workspace)
          const entry = saved.libraries.find(
            (item) => 'id' in item && item.id === input.libraryId,
          )
          if (entry && 'id' in entry) {
            entry.targetRuntime = input.targetRuntime
            entry.deploymentMethod = input.deploymentMethod
            entry.deployStale = true
          }
          return saved
        },
      },
    })
    try {
      const choose = async (index: number, optionName: string) => {
        const selector =
          document.body.querySelectorAll<HTMLButtonElement>(
            '[role="combobox"]',
          )[index]
        await act(async () => {
          selector?.focus()
          selector?.dispatchEvent(
            new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }),
          )
        })
        await act(async () => {
          Array.from(
            document.body.querySelectorAll<HTMLElement>('[role="option"]'),
          )
            .find((option) => option.textContent?.includes(optionName))
            ?.click()
        })
      }
      await choose(0, target === 'windows' ? 'Windows' : 'Linux')
      await choose(1, label)
      const save = Array.from(document.body.querySelectorAll('button')).find(
        (button) => button.textContent?.includes('Save deployment policy'),
      )
      expect(save?.disabled).toBe(false)
      await act(async () => save?.click())
      expect(submitted).toEqual({
        libraryId: active.id,
        targetRuntime: target,
        deploymentMethod: method,
      })
      const selectors =
        document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')
      expect(selectors[0]?.textContent).toContain(
        target === 'windows' ? 'Windows' : 'Linux',
      )
      expect(selectors[1]?.textContent).toContain(label)
      const savedButton = Array.from(
        document.body.querySelectorAll('button'),
      ).find((button) => button.textContent?.includes('Save deployment policy'))
      expect(savedButton?.disabled).toBe(true)
    } finally {
      uninstall()
    }
  },
)

test('target-only save retains legacy copy-first and explicit choices cannot restore it', async () => {
  const workspace = structuredClone(getMockWorkspace())
  const active = workspace.libraries.find(
    (entry) => 'id' in entry && entry.id === workspace.activeLibraryId,
  )
  expect(active && 'id' in active).toBe(true)
  if (!active || !('id' in active)) return
  active.deploymentMethod = 'copy-first'
  active.targetRuntime = 'windows'
  setMockWorkspace(workspace)
  await renderWorkspace(workspace)

  let submitted:
    | { libraryId: string; targetRuntime: string; deploymentMethod: string }
    | undefined
  const uninstall = installWailsMock({
    commands: {
      setDeploymentPolicy: (input: SetDeploymentPolicyInput) => {
        submitted = input
        const saved = structuredClone(workspace)
        const entry = saved.libraries.find(
          (item) => 'id' in item && item.id === input.libraryId,
        )
        if (entry && 'id' in entry) {
          entry.targetRuntime = input.targetRuntime
          entry.deploymentMethod = input.deploymentMethod
          entry.deployStale = true
        }
        return saved
      },
    },
  })
  try {
    const openOptions = async () => {
      const method =
        document.body.querySelectorAll<HTMLButtonElement>(
          '[role="combobox"]',
        )[1]
      await act(async () => {
        method?.focus()
        method?.dispatchEvent(
          new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }),
        )
      })
    }
    const choose = async (label: string) => {
      await openOptions()
      await act(async () => {
        Array.from(
          document.body.querySelectorAll<HTMLElement>('[role="option"]'),
        )
          .find((option) => option.textContent?.includes(label))
          ?.click()
      })
    }
    const runtime =
      document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')[0]
    await act(async () => {
      runtime?.focus()
      runtime?.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }),
      )
    })
    await act(async () => {
      Array.from(document.body.querySelectorAll<HTMLElement>('[role="option"]'))
        .find((option) => option.textContent?.includes('Linux'))
        ?.click()
    })
    const save = Array.from(document.body.querySelectorAll('button')).find(
      (button) => button.textContent?.includes('Save deployment policy'),
    )
    await act(async () => save?.click())
    expect(submitted).toEqual({
      libraryId: active.id,
      targetRuntime: 'linux',
      deploymentMethod: 'copy-first',
    })
    expect(
      document.body.querySelectorAll('[role="combobox"]')[1]?.textContent,
    ).toContain('Legacy copy-first')

    for (const label of ['Copy', 'Symbolic link']) {
      await choose(label)
      expect(
        document.body.querySelectorAll('[role="combobox"]')[1]?.textContent,
      ).toContain(label)
      await openOptions()
      expect(
        Array.from(
          document.body.querySelectorAll<HTMLElement>('[role="option"]'),
        ).some((option) => option.textContent?.includes('Legacy copy-first')),
      ).toBe(false)
      await act(async () => {
        document.body.dispatchEvent(
          new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }),
        )
      })
    }
  } finally {
    uninstall()
  }
})

test('disables policy controls while the active library has a pending task', async () => {
  const workspace = structuredClone(getMockWorkspace())
  const active = workspace.libraries.find(
    (entry) => 'id' in entry && entry.id === workspace.activeLibraryId,
  )
  expect(active && 'id' in active).toBe(true)
  if (!active || !('id' in active)) return
  active.hostRuntime = 'linux'
  active.targetRuntime = 'linux'
  active.deploymentMethod = 'copy'
  setMockWorkspace(workspace)
  await renderWorkspace(workspace)
  const taskId = `sync-in-flight-${++syncTaskSequence}`
  trackedTask = { taskId, libraryId: active.id }
  await act(async () =>
    store.set(pendingTasksAtom, [
      {
        taskId,
        libraryId: active.id,
        source: 'sync-button',
        operation: null,
        stage: null,
        percent: null,
        logTail: [],
        lastSequence: -1,
        terminal: false,
      },
    ]),
  )
  const selects =
    document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')
  expect(selects[0]?.disabled).toBe(true)
  expect(selects[1]?.disabled).toBe(true)
})

test('shows recovery-required controls after a post-replacement policy failure', async () => {
  const workspace = structuredClone(getMockWorkspace())
  for (const entry of workspace.libraries) {
    if ('id' in entry) {
      entry.hostRuntime = 'linux'
      entry.targetRuntime = 'linux'
      entry.deploymentMethod = 'copy'
    }
  }
  setMockWorkspace(workspace)
  await renderWorkspace(workspace)
  const currentWorkspace = structuredClone(workspace)
  for (const entry of currentWorkspace.libraries) {
    if ('id' in entry) {
      entry.policyUncertain = true
      entry.targetRuntime = ''
      entry.deploymentMethod = ''
    }
  }
  const uninstall = installWailsMock({
    commands: {
      setDeploymentPolicy: () => ({
        status: 'error',
        error: { code: 'IOError', data: ['manifest replacement uncertain'] },
      }),
      getLibraryWorkspace: () => structuredClone(currentWorkspace),
    },
  })
  try {
    const method =
      document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')[1]
    expect(method).not.toBeNull()
    await act(async () => {
      method?.focus()
      method?.dispatchEvent(
        new KeyboardEvent('keydown', {
          key: 'ArrowDown',
          bubbles: true,
        }),
      )
    })
    expect(document.body.querySelector('[role="option"]')).not.toBeNull()
    await act(async () => {
      Array.from(document.body.querySelectorAll<HTMLElement>('[role="option"]'))
        .find((option) => option.textContent?.includes('Symbolic link'))
        ?.click()
    })
    const save = Array.from(document.body.querySelectorAll('button')).find(
      (button) => button.textContent?.includes('Save deployment policy'),
    )
    expect(save?.disabled).toBe(false)
    await act(async () => save?.click())
    expect(method?.disabled).toBe(true)
    expect(method?.textContent).toContain('Symbolic link')
    expect(document.body.textContent).toContain('saved policy is uncertain')
  } finally {
    uninstall()
  }
})

test('locks policy controls when Save transport and authoritative refresh both fail', async () => {
  const workspace = structuredClone(getMockWorkspace())
  for (const entry of workspace.libraries) {
    if ('id' in entry) {
      entry.hostRuntime = 'linux'
      entry.targetRuntime = 'linux'
      entry.deploymentMethod = 'copy'
    }
  }
  setMockWorkspace(workspace)
  await renderWorkspace(workspace)
  const uninstall = installWailsMock({
    commands: {
      setDeploymentPolicy: () => Promise.reject(new Error('transport dropped')),
      getLibraryWorkspace: () => Promise.reject(new Error('refresh dropped')),
    },
  })
  try {
    const method =
      document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')[1]
    await act(async () => {
      method?.focus()
      method?.dispatchEvent(
        new KeyboardEvent('keydown', {
          key: 'ArrowDown',
          bubbles: true,
        }),
      )
    })
    await act(async () => {
      Array.from(document.body.querySelectorAll<HTMLElement>('[role="option"]'))
        .find((option) => option.textContent?.includes('Symbolic link'))
        ?.click()
    })
    const save = Array.from(document.body.querySelectorAll('button')).find(
      (button) => button.textContent?.includes('Save deployment policy'),
    )
    await act(async () => save?.click())
    expect(method?.disabled).toBe(true)
    expect(method?.textContent).toContain('Symbolic link')
    expect(document.body.textContent).toContain('saved policy is uncertain')
  } finally {
    uninstall()
  }
})

test('clears recovery lock after an authoritative policy refresh succeeds', async () => {
  const workspace = structuredClone(getMockWorkspace())
  for (const entry of workspace.libraries) {
    if ('id' in entry) {
      entry.hostRuntime = 'linux'
      entry.targetRuntime = 'linux'
      entry.deploymentMethod = 'copy'
    }
  }
  setMockWorkspace(workspace)
  await renderWorkspace(workspace)
  const uninstall = installWailsMock({
    commands: {
      setDeploymentPolicy: () => Promise.reject(new Error('transport dropped')),
      getLibraryWorkspace: () => structuredClone(workspace),
    },
  })
  try {
    const method =
      document.body.querySelectorAll<HTMLButtonElement>('[role="combobox"]')[1]
    await act(async () => {
      method?.focus()
      method?.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }),
      )
    })
    await act(async () => {
      Array.from(document.body.querySelectorAll<HTMLElement>('[role="option"]'))
        .find((option) => option.textContent?.includes('Symbolic link'))
        ?.click()
    })
    const save = Array.from(document.body.querySelectorAll('button')).find(
      (button) => button.textContent?.includes('Save deployment policy'),
    )
    await act(async () => save?.click())
    expect(method?.disabled).toBe(false)
    expect(method?.textContent).toContain('Copy')
    expect(document.body.textContent).not.toContain('saved policy is uncertain')
  } finally {
    uninstall()
  }
})
