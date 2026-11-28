-- Let the API set max_execution_time per query (it uses 10 s) while 15 s
-- stays the server-side maximum. The other limits are unchanged.
ALTER SETTINGS PROFILE path_query_limits
SETTINGS readonly = 2 CONST,
         max_execution_time = 15 MIN 1 MAX 15,
         max_memory_usage = 536870912 CONST;
