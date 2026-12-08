CREATE DATABASE IF NOT EXISTS school_db CHARACTER
SET
  utf8mb4 COLLATE utf8mb4_unicode_ci;

USE school_db;

CREATE TABLE
  IF NOT EXISTS `admin` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(100) NOT NULL,
    phone VARCHAR(15) NOT NULL UNIQUE,
    password VARCHAR(255) NOT NULL,
    gender VARCHAR(20) NULL,
    image VARCHAR(255) NULL,
    designation VARCHAR(100) NULL,
    subjects_array TEXT NULL,
    role TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (role IN (1, 2, 3, 4)),
    user_type TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (user_type = 1),
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX idx_admin_role_status (role, status)
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `students` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    student_uid VARCHAR(15) NOT NULL UNIQUE,
    name VARCHAR(100) NOT NULL,
    phone VARCHAR(15) NOT NULL,
    password VARCHAR(255) NOT NULL,
    gender VARCHAR(20) NULL,
    image VARCHAR(255) NULL,
    date_of_birth BIGINT NULL,
    parent_name VARCHAR(100) NULL,
    parent_phone VARCHAR(15) NULL,
    address TEXT NULL,
    user_type TINYINT UNSIGNED NOT NULL DEFAULT 2 CHECK (user_type = 2),
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX idx_students_name (name),
    INDEX idx_students_phone (phone),
    INDEX idx_students_status (status)
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `academic_sessions` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    academic_year VARCHAR(20) NOT NULL UNIQUE,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `classes` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(100) NOT NULL UNIQUE,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `sections` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    class_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(50) NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_section_class_name (class_id, name),
    UNIQUE KEY uq_section_id_class (id, class_id),
    CONSTRAINT fk_sections_class FOREIGN KEY (class_id) REFERENCES `classes` (id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `groups` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    class_id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(50) NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_group_class_name (class_id, name),
    UNIQUE KEY uq_group_id_class (id, class_id),
    CONSTRAINT fk_groups_class FOREIGN KEY (class_id) REFERENCES `classes` (id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `subjects` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    class_id BIGINT UNSIGNED NOT NULL,
    group_id BIGINT UNSIGNED NULL,
    name VARCHAR(100) NOT NULL,
    group_unique_id BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_subject_class_group_name (class_id, group_unique_id, name),
    UNIQUE KEY uq_subject_id_class (id, class_id),
    CONSTRAINT fk_subject_class FOREIGN KEY (class_id) REFERENCES `classes` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_subject_group_class FOREIGN KEY (group_id, class_id) REFERENCES `groups` (id, class_id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `student_history` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    student_id BIGINT UNSIGNED NOT NULL,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NULL,
    group_id BIGINT UNSIGNED NULL,
    section_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (section_id, 0)) STORED,
    group_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    roll_number INT UNSIGNED NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_history_roll (academic_year_id, class_id, roll_number),
    UNIQUE KEY uq_history_id_year_class (id, academic_year_id, class_id),
    UNIQUE KEY uq_history_scope (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ),
    INDEX idx_history_student_year (student_id, academic_year_id),
    INDEX idx_history_class_scope (
      academic_year_id,
      class_id,
      section_id,
      group_id,
      status
    ),
    CONSTRAINT fk_history_student FOREIGN KEY (student_id) REFERENCES `students` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_history_year FOREIGN KEY (academic_year_id) REFERENCES `academic_sessions` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_history_class FOREIGN KEY (class_id) REFERENCES `classes` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_history_section_class FOREIGN KEY (section_id, class_id) REFERENCES `sections` (id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_history_group_class FOREIGN KEY (group_id, class_id) REFERENCES `groups` (id, class_id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `auth_sessions` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    student_id BIGINT UNSIGNED NULL,
    admin_id BIGINT UNSIGNED NULL,
    token_hash CHAR(64) NOT NULL UNIQUE,
    ip_address VARCHAR(45) NULL,
    user_agent VARCHAR(500) NULL,
    expires_at BIGINT NOT NULL,
    revoked_at BIGINT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX idx_session_student (student_id),
    INDEX idx_session_admin (admin_id),
    INDEX idx_session_expiry (expires_at),
    CONSTRAINT fk_session_student FOREIGN KEY (student_id) REFERENCES `students` (id) ON DELETE CASCADE,
    CONSTRAINT fk_session_admin FOREIGN KEY (admin_id) REFERENCES `admin` (id) ON DELETE CASCADE,
    CHECK (expires_at > created_at)
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `password_reset_audits` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    owner_type VARCHAR(20) NOT NULL,
    owner_id BIGINT UNSIGNED NULL,
    phone_hash CHAR(64) NOT NULL,
    event_type VARCHAR(50) NOT NULL,
    ip_address VARCHAR(50) NULL,
    user_agent VARCHAR(500) NULL,
    created_at BIGINT NOT NULL,
    INDEX idx_reset_owner (owner_type, owner_id, created_at),
    INDEX idx_reset_phone (phone_hash, created_at)
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `file_manager` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    parent_id BIGINT UNSIGNED NULL,
    name VARCHAR(255) NOT NULL,
    type ENUM ('folder', 'file') NOT NULL,
    mime_type VARCHAR(150) NULL,
    size BIGINT UNSIGNED NOT NULL DEFAULT 0,
    stored_name VARCHAR(255) NULL UNIQUE,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX idx_file_parent (parent_id),
    CONSTRAINT fk_file_parent FOREIGN KEY (parent_id) REFERENCES `file_manager` (id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `notices` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    title VARCHAR(200) NOT NULL,
    content TEXT NULL,
    file VARCHAR(255) NULL,
    type TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (type IN (1, 2, 3)),
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_by BIGINT UNSIGNED NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX idx_notice_status_type (status, type),
    CONSTRAINT fk_notice_admin FOREIGN KEY (created_by) REFERENCES `admin` (id) ON DELETE SET NULL
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `galleries` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    title VARCHAR(200) NULL,
    description VARCHAR(500) NULL,
    image JSON NOT NULL,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX idx_gallery_status (status)
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `admin_class_access` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    admin_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NULL,
    group_id BIGINT UNSIGNED NULL,
    subject_id BIGINT UNSIGNED NULL,
    attendance_access TINYINT UNSIGNED NOT NULL DEFAULT 2 CHECK (attendance_access IN (1, 2)),
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    section_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (section_id, 0)) STORED,
    group_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    subject_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (subject_id, 0)) STORED,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_admin_class_scope (
      admin_id,
      class_id,
      section_key,
      group_key,
      subject_key
    ),
    INDEX idx_access_admin_status (admin_id, status),
    INDEX idx_access_class_scope (class_id, section_id, group_id, status),
    INDEX idx_access_subject (subject_id, class_id, status),
    INDEX idx_access_attendance (admin_id, attendance_access, status),
    CONSTRAINT fk_access_admin FOREIGN KEY (admin_id) REFERENCES `admin` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_access_class FOREIGN KEY (class_id) REFERENCES `classes` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_access_section FOREIGN KEY (section_id, class_id) REFERENCES `sections` (id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_access_group FOREIGN KEY (group_id, class_id) REFERENCES `groups` (id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_access_subject FOREIGN KEY (subject_id, class_id) REFERENCES `subjects` (id, class_id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `attendance` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NULL,
    group_id BIGINT UNSIGNED NULL,
    attendance_date BIGINT NOT NULL,
    section_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (section_id, 0)) STORED,
    group_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_by BIGINT UNSIGNED NOT NULL,
    updated_by BIGINT UNSIGNED NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_attendance_class_date (
      academic_year_id,
      class_id,
      section_key,
      group_key,
      attendance_date
    ),
    UNIQUE KEY uq_attendance_scope (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ),
    INDEX idx_attendance_date (attendance_date),
    INDEX idx_attendance_class (class_id, academic_year_id, attendance_date),
    CONSTRAINT fk_attendance_year FOREIGN KEY (academic_year_id) REFERENCES `academic_sessions` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_attendance_class FOREIGN KEY (class_id) REFERENCES `classes` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_attendance_section FOREIGN KEY (section_id, class_id) REFERENCES `sections` (id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_attendance_group FOREIGN KEY (group_id, class_id) REFERENCES `groups` (id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_attendance_created_by FOREIGN KEY (created_by) REFERENCES `admin` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_attendance_updated_by FOREIGN KEY (updated_by) REFERENCES `admin` (id) ON DELETE SET NULL
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `attendance_records` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    attendance_id BIGINT UNSIGNED NOT NULL,
    student_history_id BIGINT UNSIGNED NOT NULL,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NULL,
    group_id BIGINT UNSIGNED NULL,
    section_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (section_id, 0)) STORED,
    group_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3, 4, 5)),
    remarks VARCHAR(255) NULL,
    marked_by BIGINT UNSIGNED NOT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_attendance_student (attendance_id, student_history_id),
    INDEX idx_records_student (student_history_id, status),
    INDEX idx_records_class_year (class_id, academic_year_id),
    CONSTRAINT fk_records_attendance FOREIGN KEY (
      attendance_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) REFERENCES `attendance` (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) ON DELETE RESTRICT,
    CONSTRAINT fk_records_student FOREIGN KEY (
      student_history_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) REFERENCES `student_history` (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) ON DELETE RESTRICT,
    CONSTRAINT fk_records_admin FOREIGN KEY (marked_by) REFERENCES `admin` (id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `exams` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    title VARCHAR(150) NOT NULL,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    exam_type TINYINT UNSIGNED NOT NULL,
    start_date BIGINT NULL,
    routine VARCHAR(255) NULL,
    result_status TINYINT UNSIGNED NOT NULL DEFAULT 2 CHECK (result_status IN (1, 2)),
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_exam_name (academic_year_id, title),
    UNIQUE KEY uq_exam_id_year (id, academic_year_id),
    INDEX idx_exam_year_status (academic_year_id, status),
    INDEX idx_exam_start_date (start_date),
    CONSTRAINT fk_exam_year FOREIGN KEY (academic_year_id) REFERENCES academic_sessions (id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `exam_classes` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    exam_id BIGINT UNSIGNED NOT NULL,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NULL,
    group_id BIGINT UNSIGNED NULL,
    section_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (section_id, 0)) STORED,
    group_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_exam_class_scope (exam_id, class_id, section_key, group_key),
    UNIQUE KEY uq_exam_class_id_year_class (id, academic_year_id, class_id),
    UNIQUE KEY uq_exam_class_scope_ref (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ),
    UNIQUE KEY uq_exam_class_final_scope (
      id,
      exam_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ),
    INDEX idx_exam_classes_class (exam_id, class_id, status),
    CONSTRAINT fk_exam_classes_exam FOREIGN KEY (exam_id, academic_year_id) REFERENCES `exams` (id, academic_year_id) ON DELETE RESTRICT,
    CONSTRAINT fk_exam_classes_class FOREIGN KEY (class_id) REFERENCES `classes` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_exam_classes_section FOREIGN KEY (section_id, class_id) REFERENCES `sections` (id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_exam_classes_group FOREIGN KEY (group_id, class_id) REFERENCES `groups` (id, class_id) ON DELETE RESTRICT
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `exam_subjects` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    exam_class_id BIGINT UNSIGNED NOT NULL,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    subject_id BIGINT UNSIGNED NOT NULL,
    written_full_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    written_pass_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    mcq_full_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    mcq_pass_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    practical_full_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    practical_pass_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_exam_class_subject (exam_class_id, subject_id),
    UNIQUE KEY uq_exam_subject_scope (id, exam_class_id, academic_year_id, class_id),
    INDEX idx_exam_subject_subject (subject_id, class_id),
    CONSTRAINT fk_exam_subject_class FOREIGN KEY (exam_class_id, academic_year_id, class_id) REFERENCES `exam_classes` (id, academic_year_id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_exam_subject_subject FOREIGN KEY (subject_id, class_id) REFERENCES `subjects` (id, class_id) ON DELETE RESTRICT,
    CHECK (written_full_marks >= 0),
    CHECK (
      written_pass_marks >= 0
      AND written_pass_marks <= written_full_marks
    ),
    CHECK (mcq_full_marks >= 0),
    CHECK (
      mcq_pass_marks >= 0
      AND mcq_pass_marks <= mcq_full_marks
    ),
    CHECK (practical_full_marks >= 0),
    CHECK (
      practical_pass_marks >= 0
      AND practical_pass_marks <= practical_full_marks
    )
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `exam_results` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    exam_subject_id BIGINT UNSIGNED NOT NULL,
    exam_class_id BIGINT UNSIGNED NOT NULL,
    student_history_id BIGINT UNSIGNED NOT NULL,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NULL,
    group_id BIGINT UNSIGNED NULL,
    section_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (section_id, 0)) STORED,
    group_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    written_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    mcq_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    practical_marks DECIMAL(8, 2) NOT NULL DEFAULT 0,
    total_obtained_marks DECIMAL(8, 2) GENERATED ALWAYS AS (written_marks + mcq_marks + practical_marks) STORED,
    grade_point DECIMAL(3, 2) NULL CHECK (
      grade_point IS NULL
      OR grade_point BETWEEN 0 AND 5
    ),
    letter_grade VARCHAR(5) NULL,
    pass_status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (pass_status IN (1, 2)),
    entered_by BIGINT UNSIGNED NOT NULL,
    updated_by BIGINT UNSIGNED NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_exam_student_result (exam_subject_id, student_history_id),
    INDEX idx_result_student (student_history_id),
    INDEX idx_result_class (class_id, academic_year_id),
    INDEX idx_result_exam_class (exam_class_id, academic_year_id, class_id),
    CONSTRAINT fk_result_exam_subject FOREIGN KEY (
      exam_subject_id,
      exam_class_id,
      academic_year_id,
      class_id
    ) REFERENCES `exam_subjects` (id, exam_class_id, academic_year_id, class_id) ON DELETE RESTRICT,
    CONSTRAINT fk_result_exam_scope FOREIGN KEY (
      exam_class_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) REFERENCES `exam_classes` (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) ON DELETE RESTRICT,
    CONSTRAINT fk_result_student FOREIGN KEY (
      student_history_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) REFERENCES `student_history` (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) ON DELETE RESTRICT,
    CONSTRAINT fk_result_entered_by FOREIGN KEY (entered_by) REFERENCES `admin` (id) ON DELETE RESTRICT,
    CONSTRAINT fk_result_updated_by FOREIGN KEY (updated_by) REFERENCES `admin` (id) ON DELETE SET NULL,
    CHECK (written_marks >= 0),
    CHECK (mcq_marks >= 0),
    CHECK (practical_marks >= 0)
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

CREATE TABLE
  IF NOT EXISTS `exam_final_results` (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    exam_id BIGINT UNSIGNED NOT NULL,
    exam_class_id BIGINT UNSIGNED NOT NULL,
    academic_year_id BIGINT UNSIGNED NOT NULL,
    class_id BIGINT UNSIGNED NOT NULL,
    student_history_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NULL,
    group_id BIGINT UNSIGNED NULL,
    section_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (section_id, 0)) STORED,
    group_key BIGINT UNSIGNED GENERATED ALWAYS AS (IFNULL (group_id, 0)) STORED,
    roll_number INT UNSIGNED NOT NULL,
    student_name VARCHAR(100) NOT NULL,
    subject_results JSON NOT NULL,
    total_full_marks DECIMAL(10, 2) NOT NULL DEFAULT 0,
    total_obtained_marks DECIMAL(10, 2) NOT NULL DEFAULT 0,
    gpa DECIMAL(3, 2) NOT NULL DEFAULT 0,
    grade VARCHAR(5) NOT NULL DEFAULT 'F',
    pass_status TINYINT UNSIGNED NOT NULL DEFAULT 1 CHECK (pass_status IN (1, 2)),
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    UNIQUE KEY uq_final_exam_student (exam_class_id, student_history_id),
    INDEX idx_final_exam_class (exam_id, class_id, academic_year_id),
    INDEX idx_final_roll (exam_class_id, roll_number),
    INDEX idx_final_grade (exam_id, grade),
    CONSTRAINT fk_final_exam_class FOREIGN KEY (
      exam_class_id,
      exam_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) REFERENCES `exam_classes` (
      id,
      exam_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) ON DELETE RESTRICT,
    CONSTRAINT fk_final_student FOREIGN KEY (
      student_history_id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) REFERENCES `student_history` (
      id,
      academic_year_id,
      class_id,
      section_key,
      group_key
    ) ON DELETE RESTRICT,
    CHECK (total_full_marks >= 0),
    CHECK (total_obtained_marks >= 0),
    CHECK (total_obtained_marks <= total_full_marks),
    CHECK (gpa BETWEEN 0 AND 5)
  ) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;