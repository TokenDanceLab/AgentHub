import { useSyncExternalStore } from 'react'

type Listener = () => void
type Updater<T> = Partial<T> | ((prev: T) => T)

export type Store<T> = {
  getState: () => T
  setState: (next: Updater<T>) => void
  subscribe: (listener: Listener) => () => void
}

export function createStore<T extends object>(initial: T): Store<T> {
  let state = initial
  const listeners = new Set<Listener>()

  return {
    getState: () => state,
    setState(updater) {
      const next = typeof updater === 'function' ? updater(state) : { ...state, ...updater }
      if (Object.is(next, state)) return
      state = next
      for (const listener of listeners) listener()
    },
    subscribe(listener) {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
  }
}

export function useStore<T extends object, S>(store: Store<T>, selector: (state: T) => S): S {
  return useSyncExternalStore(
    store.subscribe,
    () => selector(store.getState()),
    () => selector(store.getState()),
  )
}
