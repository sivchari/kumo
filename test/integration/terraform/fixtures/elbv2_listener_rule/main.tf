resource "aws_vpc" "this" {
  cidr_block = "10.71.0.0/16"
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.this.id
  cidr_block        = "10.71.1.0/24"
  availability_zone = "us-east-1a"
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.this.id
  cidr_block        = "10.71.2.0/24"
  availability_zone = "us-east-1b"
}

resource "aws_security_group" "this" {
  name   = "tf-elbv2-listener-rule-sg"
  vpc_id = aws_vpc.this.id
}

resource "aws_lb" "this" {
  name               = "tf-elbv2-listener-rule-lb"
  internal           = true
  load_balancer_type = "application"
  security_groups    = [aws_security_group.this.id]
  subnets            = [aws_subnet.a.id, aws_subnet.b.id]

  tags = {
    Name = "tf-elbv2-listener-rule-lb"
  }
}

resource "aws_lb_target_group" "this" {
  name     = "tf-elbv2-listener-rule-tg"
  port     = 80
  protocol = "HTTP"
  vpc_id   = aws_vpc.this.id
}

resource "aws_lb_listener" "this" {
  load_balancer_arn = aws_lb.this.arn
  port              = 80
  protocol          = "HTTP"

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.this.arn
  }

  tags = {
    Name = "tf-elbv2-listener-rule-listener"
  }
}

resource "aws_lb_listener_rule" "this" {
  listener_arn = aws_lb_listener.this.arn
  priority     = 10

  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.this.arn
  }

  condition {
    path_pattern {
      values = ["/api/*"]
    }
  }

  condition {
    host_header {
      values = ["api.example.com"]
    }
  }

  tags = {
    Name = "tf-elbv2-listener-rule-rule"
  }
}

# Looks the listener up as a module given only the load balancer would, which
# lists the listeners of that load balancer.
data "aws_lb_listener" "by_port" {
  load_balancer_arn = aws_lb.this.arn
  port              = 80

  depends_on = [aws_lb_listener.this]

  lifecycle {
    postcondition {
      condition     = self.arn == aws_lb_listener.this.arn
      error_message = "the listener found on port 80 is not the one created"
    }
  }
}
