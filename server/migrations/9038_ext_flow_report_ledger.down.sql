DROP TRIGGER IF EXISTS ext_flow_node_run_history ON ext_flow_node_run;
DROP FUNCTION IF EXISTS ext_flow_record_step();
DROP FUNCTION IF EXISTS ext_flow_root_run(UUID);
DROP TABLE IF EXISTS ext_flow_failure;
DROP TABLE IF EXISTS ext_flow_task_issue;
