-- +goose Up
-- Web registration creates disabled versions only. The database operator
-- independently confirms the exact offer, approval and previous live version.
-- +goose StatementBegin
CREATE PROCEDURE pub_release_offer(target uuid, approval text, previous uuid, enable boolean)
LANGUAGE plpgsql AS $$
DECLARE item pub_offers; current_id uuid;
BEGIN
 SELECT * INTO STRICT item FROM pub_offers WHERE id=target AND approval_ref=approval;
 PERFORM pg_advisory_xact_lock(hashtextextended('offer:'||item.product,0));
 SELECT id INTO current_id FROM pub_offers WHERE product=item.product AND available FOR UPDATE;
 IF enable IS NULL OR current_id IS DISTINCT FROM previous OR
    (enable AND current_id=target) OR (NOT enable AND current_id IS DISTINCT FROM target) THEN
    RAISE EXCEPTION 'offer state changed; verify current version';
 END IF;
 IF enable THEN
    PERFORM id FROM pub_resources WHERE id=ANY(item.resources) ORDER BY id FOR SHARE;
    IF (SELECT count(*) FROM pub_live WHERE id=ANY(item.resources) AND public_listed AND NOT public_full) <> cardinality(item.resources) THEN
       RAISE EXCEPTION 'verify resource availability and approved audience';
    END IF;
 END IF;
 UPDATE pub_offers SET available=false WHERE id=current_id;
 IF enable THEN UPDATE pub_offers SET available=true WHERE id=target; END IF;
 INSERT INTO audit_log(action,object_type,object_id,reason,version,change_summary)
 VALUES(CASE WHEN enable THEN 'offer.publish' ELSE 'offer.withdraw' END,'offer',target::text,approval,item.version,
        item.product||' · '||coalesce(current_id::text,'—')||' → '||CASE WHEN enable THEN target::text ELSE '—' END);
END $$;
-- +goose StatementEnd
REVOKE EXECUTE ON PROCEDURE pub_release_offer(uuid,text,uuid,boolean) FROM PUBLIC;

-- +goose Down
DROP PROCEDURE pub_release_offer(uuid,text,uuid,boolean);
