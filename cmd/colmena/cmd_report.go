package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"text/tabwriter"
)

func cmdReport(ctx context.Context, args []string) error {
	if len(args) != 1 || (args[0] != "sizing" && args[0] != "prospects") {
		return errors.New("usage: colmena report sizing|prospects")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	if args[0] == "prospects" {
		const path = "private/prospects.md"
		n, err := prospectsReport(ctx, db, path)
		if err == nil {
			fmt.Printf("wrote %d prospects to %s\n", n, path)
		}
		return err
	}

	rows, err := db.QueryContext(ctx, `
SELECT segment,
    CASE WHEN staff_max IS NULL THEN 'unknown' WHEN staff_max <= 5 THEN '0-5' WHEN staff_max <= 10 THEN '6-10'
         WHEN staff_max <= 30 THEN '11-30' WHEN staff_max <= 50 THEN '31-50'
         ELSE '51+' END AS band,
    COUNT(*) AS accounts,
    SUM(CASE WHEN levels LIKE '%,%' THEN 1 ELSE 0 END) AS multi_level,
    SUM(CASE WHEN email IS NOT NULL THEN 1 ELSE 0 END) AS with_email,
    SUM(CASE WHEN phone IS NOT NULL THEN 1 ELSE 0 END) AS with_phone,
    SUM(CASE WHEN website IS NOT NULL THEN 1 ELSE 0 END) AS with_website
FROM accounts
GROUP BY segment,
    CASE WHEN staff_max IS NULL THEN 'unknown' WHEN staff_max <= 5 THEN '0-5' WHEN staff_max <= 10 THEN '6-10'
         WHEN staff_max <= 30 THEN '11-30' WHEN staff_max <= 50 THEN '31-50'
         ELSE '51+' END
ORDER BY segment, MIN(staff_max)`)
	if err != nil {
		return err
	}
	defer rows.Close()

	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "segment\tstaff\taccounts\tmulti-level\temail\tphone\twebsite\t")
	for rows.Next() {
		var seg, band string
		var n, multi, email, phone, web int
		if err := rows.Scan(&seg, &band, &n, &multi, &email, &phone, &web); err != nil {
			return err
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\t%s\t%s\t\n", seg, band, n, multi,
			pct(email, n), pct(phone, n), pct(web, n))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	return enrollmentReport(ctx, db)
}

// enrollmentReport groups school accounts by SEP enrollment.
func enrollmentReport(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `
WITH b AS (
    SELECT *, CASE
        WHEN students IS NULL THEN 9 WHEN students < 80 THEN 1 WHEN students <= 100 THEN 2
        WHEN students <= 300 THEN 3 WHEN students <= 500 THEN 4 WHEN students <= 1000 THEN 5
        ELSE 6 END AS band
    FROM accounts WHERE segment = 'school_k6')
SELECT band, COUNT(*),
    SUM(CASE WHEN levels LIKE '%preescolar%' AND levels LIKE '%primaria%' THEN 1 ELSE 0 END),
    ISNULL(SUM(students), 0),
    SUM(CASE WHEN email IS NOT NULL THEN 1 ELSE 0 END),
    SUM(CASE WHEN phone IS NOT NULL THEN 1 ELSE 0 END),
    SUM(CASE WHEN website IS NOT NULL THEN 1 ELSE 0 END)
FROM b GROUP BY band ORDER BY band`)
	if err != nil {
		return err
	}
	defer rows.Close()
	labels := map[int]string{1: "under 80", 2: "80-100", 3: "101-300", 4: "301-500",
		5: "501-1000", 6: "over 1000", 9: "unknown"}
	fmt.Println("\nschools by SEP enrollment (students)")
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "students\tschools\tpre+primary\ttotal students\temail\tphone\twebsite\t")
	for rows.Next() {
		var band, n, both, students, email, phone, web int
		if err := rows.Scan(&band, &n, &both, &students, &email, &phone, &web); err != nil {
			return err
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%s\t%s\t%s\t\n", labels[band], n, both, students,
			pct(email, n), pct(phone, n), pct(web, n))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return tw.Flush()
}

func pct(part, whole int) string {
	if whole == 0 {
		return "-"
	}
	return fmt.Sprintf("%d%%", part*100/whole)
}
