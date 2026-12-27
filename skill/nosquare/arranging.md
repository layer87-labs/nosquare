# Trying furniture in a room

The person says "bed on the left, wardrobe on the right, and turn it all round". You try it, look at the facts and answer.
Nothing is stored until the person wants one of the tries to stay. This is done with the tool `try_arrangement`; a building of
one single room is enough.

1. **See the room.** `try_arrangement` without `pieces`. It returns the corners, doors, windows, sockets and radiators, and the
   pieces that are there. x runs to the right and y up in the plan, in mm from its lower left; a place is the **middle** of a piece.
   Under a slope `lowest_ceiling` and `highest_ceiling` differ.
   `turn` is counter-clockwise: 0 has the back towards the lower edge, 90 towards the right, 180 the upper, 270 the left edge.
2. **Ask for missing sizes once**, all together: width, depth and height of the pieces the person names. Width runs along the back.
   What the person has not measured is written with `~` if they estimate it and left out if nobody knows. Do not take sizes from
   memory or from a shop on your own.
3. **Try.** One call holds everything: `id` for a piece that is there, `template` with x and y for a new one (`box` for anything
   without a template of its own), `without` for what should go. What you do not name stays where it is. For a piece at a wall the
   middle is half its depth away from the wall; at 90 and 270 degrees the width runs from bottom to top.
   **Left and right are as in the plan.** Who stands in the door may see it the other way round: when the person may mean that, ask
   once. The answer has two pictures: the room in 3D, seen from the lower side of the plan, and the plan. **Show them.** `from` looks
   from a corner instead, and then left and right may differ: `seen_from` says which it was. `picture: "none"` saves the pictures
   while you are still correcting a place. A name with (?) stands for a piece of which a size is not known.
4. **Read `facts` before you answer.** If something overlaps or reaches through a wall and the person did not ask for that, move it
   and try again. Tell the person the rest with its measures, such as a leaf that opens only halfway or a socket behind the wardrobe,
   and everything under `unknown` and `notes`: a piece that does not stand where you asked for, or an
   estimate in place of a measure. Whether it looks good is up to the person. The widths of ways are no rule of a standard.
5. **Another idea** is another call. Several tries are not kept: name them in the conversation and repeat the call for the one that
   the person comes back to.
6. **Store** only the one the person chooses: `edit_model` with the operation `{op: "arrange", arrange: {room, pieces, without}}` and
   the same values, first without `confirm`, then with it after a yes. It is one version and can be undone. Pieces in
   `without` are marked as gone and keep their sizes; with their `id` they come back. `planned: true` marks a piece nobody has yet,
   `planned: false` one that has arrived; `place` takes it too. A change of colour or size alone leaves the place as it was measured.

A door opens into a room only if somebody has recorded that. When `opens` is `unknown`, ask on which side the hinges are and
whether it opens into the room, and record it with `edit_model` (`set` the opening: `hinge`, the point of that edge, and `swing`, the id
of the room it opens into).
