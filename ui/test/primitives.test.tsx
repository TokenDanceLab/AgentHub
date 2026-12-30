import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createRef } from 'react'
import { afterEach, beforeAll, expect, test, vi } from 'vitest'
import {
  Button, Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger, Input, Textarea,
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui'

// jsdom has no layout or pointer capture. Let Radix manage real focus and events.
beforeAll(() => {
  const missing = ['scrollIntoView', 'hasPointerCapture'].filter(key => !(key in Element.prototype))
  for (const key of missing) {
    Object.defineProperty(Element.prototype, key, { configurable: true, value: () => false })
  }
  return () => { for (const key of missing) Reflect.deleteProperty(Element.prototype, key) }
})
afterEach(cleanup)

test('fields keep native validation and only explicit submit buttons submit the form', async () => {
  const user = userEvent.setup()
  const submit = vi.fn()
  const title = createRef<HTMLInputElement>()
  render(
    <form onSubmit={event => {
      event.preventDefault()
      submit(Object.fromEntries(new FormData(event.currentTarget)))
    }}>
      <Input ref={title} aria-label="Title" name="title" required />
      <Textarea aria-label="Goal" name="goal" rows={5} />
      <Button size="sm" onClick={() => title.current?.focus()}>Edit</Button>
      <Button type="submit" variant="success">Save</Button>
      <Button variant="link" asChild><a href="#help">Help</a></Button>
    </form>,
  )

  const save = screen.getByRole('button', { name: 'Save' })
  await user.click(save)
  expect(submit).not.toHaveBeenCalled()
  await user.type(screen.getByLabelText('Goal'), 'Deliver')
  await user.type(screen.getByLabelText('Title'), 'Review')
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  expect(document.activeElement).toBe(title.current)
  expect(submit).not.toHaveBeenCalled()
  expect(screen.getByRole('link', { name: 'Help' }).hasAttribute('type')).toBe(false)
  await user.click(save)
  expect(submit.mock.calls).toEqual([[{ title: 'Review', goal: 'Deliver' }]])
})

test('select skips disabled choices, updates the form and restores focus inside a dialog', async () => {
  const user = userEvent.setup()
  const change = vi.fn()
  render(
    <Dialog>
      <DialogTrigger asChild><Button>New work</Button></DialogTrigger>
      <DialogContent>
        <DialogTitle>New work</DialogTitle>
        <DialogDescription>Choose a repository</DialogDescription>
        <form aria-label="Work">
          <Select name="repo" required defaultValue="one" onValueChange={change}>
            <SelectTrigger aria-label="Repository"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="one">First</SelectItem>
              <SelectItem value="locked" disabled>Locked</SelectItem>
              <SelectItem value="two">Second</SelectItem>
            </SelectContent>
          </Select>
        </form>
      </DialogContent>
    </Dialog>,
  )
  const opener = screen.getByRole('button', { name: 'New work' })
  await user.click(opener)
  const trigger = screen.getByRole('combobox', { name: 'Repository' })
  await user.click(trigger)
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('option', { name: 'First' })))
  await user.keyboard('{ArrowDown}')
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('option', { name: 'Second' })))
  await user.keyboard('{Enter}')
  await waitFor(() => expect(document.activeElement).toBe(trigger))
  expect(change.mock.calls).toEqual([['two']])
  expect(trigger.textContent).toBe('Second')
  expect(new FormData(screen.getByRole<HTMLFormElement>('form')).get('repo')).toBe('two')

  await user.keyboard('{ArrowDown}')
  await screen.findByRole('listbox')
  await user.keyboard('{Escape}')
  await waitFor(() => expect(document.activeElement).toBe(trigger))
  expect(change).toHaveBeenCalledOnce()
  await user.keyboard('{Escape}')
  await waitFor(() => expect(document.activeElement).toBe(opener))
})

test('the repository filter can be cleared without inserting stylesheets under the engine CSP', async () => {
  const user = userEvent.setup()
  const change = vi.fn()
  const initial = new Set(document.querySelectorAll('style'))
  render(
    <Select defaultValue="one" onValueChange={change}>
      <SelectTrigger aria-label="Repository"><SelectValue placeholder="All repositories" /></SelectTrigger>
      <SelectContent>
        <SelectItem value="">All repositories</SelectItem>
        <SelectItem value="one">First</SelectItem>
      </SelectContent>
    </Select>,
  )
  const trigger = screen.getByRole('combobox', { name: 'Repository' })
  expect(trigger.textContent).toBe('First')
  await user.click(trigger)
  await screen.findByRole('listbox')
  expect(Array.from(document.querySelectorAll('style')).filter(node => !initial.has(node))).toEqual([])
  await user.click(screen.getByRole('option', { name: 'All repositories' }))
  await waitFor(() => expect(document.activeElement).toBe(trigger))
  expect(change.mock.calls).toEqual([['']])
  expect(trigger.textContent).toBe('All repositories')
})
