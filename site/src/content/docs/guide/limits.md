---
title: Limits
description: What Nosquare is not, and what does not work yet.
---

## What it is not

- **Not a permit document.** Building authorities want drawings by a person who is entitled to submit them. A model from this program can shorten that person's work. It does not replace their signature.
- **Not a surveyor.** Boundaries, official heights and anything with legal weight need one.
- **Not a structural engineer.** The program does not know which wall carries the house. It stores what you tell it. Ask an engineer before you open a wall.
- **Not a cable detector.** It shows lines where somebody recorded them. Before you drill, use a detector anyway. An empty wall in the model can mean that nobody looked.
- **Not for ordering windows.** The window fitter measures again, and should.

## What does not work yet

Nosquare is young. File formats can still change before version 1.0; the [changelog](https://github.com/layer87-labs/nosquare/blob/main/CHANGELOG.md) says when.

- The file for BIM programs (IFC) has the building without its pipes, cables and furniture. There is no import of laser scans.
- The figures on [accuracy](../accuracy/) come from computed houses. A real house has not been compared yet.
- How far WLAN and Thread reach is an [estimate](https://github.com/layer87-labs/nosquare/blob/main/docs/radio.md) without furniture, people, neighbours and reflections. Measure on site before you rely on it.
- The terrain follows the points you measured. Between them it is interpolated, and the model says so. Walls and banks between two levels make a step when their top and foot were measured. Where the ground between two points of a line is not straight, the depth of the line there is shown as unknown.
- What water does on a surface, how steep something may be, and whether a wall or bank holds is not calculated. That needs a professional.
- Curved walls are approximated by straight pieces.
- The measuring sheet and the dictation know English and German.
- There is no editor with a mouse. On a server you type in the lengths of a room in the browser, or your AI does it. On your own computer, rooms are described in text files, by you or by an AI.

## What it will not become

A CAD program, an energy calculator or a cloud service that you have to sign up for.
