CREATE SETTINGS PROFILE IF NOT EXISTS path_query_limits
SETTINGS readonly = 2 CONST,
         max_execution_time = 15 CONST,
         max_memory_usage = 536870912 CONST;
