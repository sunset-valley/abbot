-- Each agent now works in its own room folder (rooms/<room>/<agent>), but a
-- provider session stays bound to the folder it was created in: a session
-- from before that change kept writing to the shared room folder, where its
-- files were never uploaded, and could not write its agent memory. Every
-- agent starts a fresh session once.
UPDATE agent_room_state SET provider_session = '';
